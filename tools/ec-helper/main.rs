use std::collections::HashMap;
use std::io::{self, BufRead, BufReader, Write};
use std::panic::{self, AssertUnwindSafe};

use effectcraft_effects::{Buf, EffectCtx, EffectEnv, EffectSpec, Params, registry};
use effectcraft_keyframe::Value;
use effectcraft_project::ParamUi;
use effectcraft_raster::Image;
use serde::{Deserialize, Serialize};

const PROTOCOL_VERSION: i32 = 1;

#[derive(Deserialize)]
struct Request {
    op: String,
    #[serde(default)]
    path: String,
    #[serde(default)]
    id: String,
    #[serde(default)]
    instance: u64,
    #[serde(default)]
    width: u32,
    #[serde(default)]
    height: u32,
    #[serde(default)]
    time: f64,
    #[serde(default)]
    fps: f64,
    #[serde(default)]
    params: Vec<ParamInput>,
    #[serde(default)]
    pixels: String,
}

#[derive(Deserialize)]
struct ParamInput {
    #[serde(default)]
    id: String,
    #[serde(default)]
    value: f64,
    #[serde(default)]
    x: f64,
    #[serde(default)]
    y: f64,
    #[serde(default)]
    z: f64,
    #[serde(default)]
    r: f64,
    #[serde(default)]
    g: f64,
    #[serde(default)]
    b: f64,
    #[serde(default)]
    a: f64,
    #[serde(default)]
    text: String,
}

#[derive(Serialize)]
struct ParamDescriptorOut {
    id: String,
    name: String,
    #[serde(rename = "type")]
    kind: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    default: Option<serde_json::Value>,
    #[serde(skip_serializing_if = "Option::is_none")]
    min: Option<f64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    max: Option<f64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    decimals: Option<u8>,
    #[serde(skip_serializing_if = "Option::is_none")]
    integer: Option<bool>,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    options: Vec<String>,
}

#[derive(Serialize)]
struct EffectManifestOut {
    id: String,
    name: String,
    category: String,
    path: String,
    params: Vec<ParamDescriptorOut>,
}

#[derive(Serialize)]
struct Response {
    ok: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    protocol: Option<i32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    name: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    error: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    width: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    height: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pixels: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    effects: Option<Vec<EffectManifestOut>>,
}

impl Response {
    fn err(msg: impl Into<String>) -> Self {
        Self {
            ok: false,
            protocol: None,
            name: None,
            error: Some(msg.into()),
            width: None,
            height: None,
            pixels: None,
            effects: None,
        }
    }
}

fn manifest_from_spec(spec: &EffectSpec) -> EffectManifestOut {
    let mut params = Vec::new();
    for ps in &spec.params {
        if matches!(ps.ui, ParamUi::Hidden | ParamUi::Layer | ParamUi::Mask | ParamUi::Path | ParamUi::Gradient) {
            continue;
        }
        let (kind, default, min, max, decimals, integer, options) = match (&ps.ui, &ps.default) {
            (ParamUi::Slider { min, max, slider_min, slider_max, decimals }, Value::Scalar(v)) => {
                let lo = if slider_min.is_finite() { *slider_min } else { *min };
                let hi = if slider_max.is_finite() { *slider_max } else { *max };
                let lo = if lo.is_finite() { lo } else { -1000.0 };
                let hi = if hi.is_finite() { hi } else { 1000.0 };
                ("slider", Some(serde_json::json!(v)), Some(lo), Some(hi), Some(*decimals), Some(*decimals == 0), Vec::new())
            }
            (ParamUi::Percent, Value::Scalar(v)) => {
                ("slider", Some(serde_json::json!(v)), Some(0.0), Some(100.0), Some(1), Some(false), Vec::new())
            }
            (ParamUi::Angle, Value::Scalar(v)) => {
                ("angle", Some(serde_json::json!(v)), Some(-360.0), Some(360.0), Some(1), Some(false), Vec::new())
            }
            (ParamUi::Pixels, Value::Scalar(v)) => {
                ("slider", Some(serde_json::json!(v)), Some(0.0), Some(500.0), Some(1), Some(false), Vec::new())
            }
            (ParamUi::Number, Value::Scalar(v)) => {
                ("slider", Some(serde_json::json!(v)), Some(-1000.0), Some(1000.0), Some(2), Some(false), Vec::new())
            }
            (ParamUi::Checkbox, Value::Bool(b)) => {
                ("checkbox", Some(serde_json::json!(b)), Some(0.0), Some(1.0), Some(0), Some(true), Vec::new())
            }
            (ParamUi::Popup { options }, Value::Enum(idx)) => {
                ("popup", Some(serde_json::json!(*idx as f64)), Some(0.0), Some(options.len().saturating_sub(1) as f64), Some(0), Some(true), options.clone())
            }
            (ParamUi::Color, Value::Color(c)) => {
                ("color", Some(serde_json::json!(c[0])), Some(0.0), Some(1.0), Some(3), Some(false), Vec::new())
            }
            (ParamUi::Point, Value::Vec2(pt)) => {
                ("point", Some(serde_json::json!(pt[0])), Some(-2.0), Some(2.0), Some(3), Some(false), Vec::new())
            }
            (ParamUi::Point3, Value::Vec3(pt)) => {
                ("point", Some(serde_json::json!(pt[0])), Some(-2.0), Some(2.0), Some(3), Some(false), Vec::new())
            }
            (ParamUi::Text, Value::Str(s)) => {
                ("string", Some(serde_json::json!(s)), None, None, None, None, Vec::new())
            }
            (_, Value::Scalar(v)) => {
                ("slider", Some(serde_json::json!(v)), Some(-1000.0), Some(1000.0), Some(2), Some(false), Vec::new())
            }
            (_, Value::Bool(b)) => {
                ("checkbox", Some(serde_json::json!(b)), Some(0.0), Some(1.0), Some(0), Some(true), Vec::new())
            }
            (_, Value::Enum(idx)) => {
                ("popup", Some(serde_json::json!(*idx as f64)), Some(0.0), Some(10.0), Some(0), Some(true), Vec::new())
            }
            _ => continue,
        };
        params.push(ParamDescriptorOut {
            id: ps.id.to_string(),
            name: ps.name.to_string(),
            kind: kind.to_string(),
            default,
            min,
            max,
            decimals,
            integer,
            options,
        });
    }
    EffectManifestOut {
        id: spec.id.to_string(),
        name: spec.name.to_string(),
        category: spec.category.to_string(),
        path: format!("ec:{}", spec.id),
        params,
    }
}

fn resolve_spec<'a>(id: &str, path: &str) -> Option<&'a EffectSpec> {
    let key = if !id.is_empty() {
        id
    } else if let Some(rest) = path.strip_prefix("ec:") {
        rest
    } else if let Some(rest) = path.strip_prefix("effectcraft:") {
        rest
    } else {
        path
    };
    registry().iter().find(|s| s.id == key)
}

fn build_params(spec: &EffectSpec, inputs: &[ParamInput], w: f64, h: f64) -> Params {
    let mut values: HashMap<String, Value> = HashMap::with_capacity(spec.params.len());
    for ps in &spec.params {
        let mut def = ps.default.clone();
        // EffectCraft point defaults are fractions of layer size; convert to layer pixels.
        if matches!(ps.ui, ParamUi::Point) {
            if let Value::Vec2([fx, fy]) = def {
                def = Value::Vec2([fx * w, fy * h]);
            }
        }
        values.insert(ps.id.to_string(), def);
    }

    for inp in inputs {
        if inp.id.is_empty() {
            continue;
        }
        if let Some(ps) = spec.params.iter().find(|p| p.id == inp.id) {
            let v = match &ps.default {
                Value::Scalar(_) => Value::Scalar(inp.value),
                Value::Bool(_) => Value::Bool(inp.value >= 0.5),
                Value::Enum(_) => Value::Enum(inp.value.max(0.0).round() as u32),
                Value::Vec2(_) => {
                    let x = if inp.x != 0.0 || inp.y != 0.0 { inp.x } else { inp.value };
                    let y = if inp.x != 0.0 || inp.y != 0.0 { inp.y } else { 0.5 };
                    if x.abs() <= 2.0 && y.abs() <= 2.0 {
                        Value::Vec2([x * w, y * h])
                    } else {
                        Value::Vec2([x, y])
                    }
                }
                Value::Vec3(_) => Value::Vec3([inp.x, inp.y, inp.z]),
                Value::Color(_) => {
                    let a = if inp.a > 0.0 { inp.a } else { 1.0 };
                    Value::Color([inp.r, inp.g, inp.b, a])
                }
                Value::Str(_) => Value::Str(inp.text.clone()),
                other => other.clone(),
            };
            values.insert(inp.id.clone(), v);
        }
    }
    Params { values }
}

fn rgba8_to_image(raw: &[u8], w: u32, h: u32) -> Image {
    let mut img = Image::new(w, h);
    let inv = 1.0_f32 / 255.0;
    for (dst, chunk) in img.data.iter_mut().zip(raw.chunks_exact(4)) {
        let a = f32::from(chunk[3]) * inv;
        dst[0] = f32::from(chunk[0]) * inv * a;
        dst[1] = f32::from(chunk[1]) * inv * a;
        dst[2] = f32::from(chunk[2]) * inv * a;
        dst[3] = a;
    }
    img
}

fn buf_to_rgba8(buf: &Buf, w: u32, h: u32) -> Vec<u8> {
    let mut out = vec![0u8; w as usize * h as usize * 4];
    let ox = buf.offset[0].round() as i64;
    let oy = buf.offset[1].round() as i64;
    let bw = buf.img.width as i64;
    let bh = buf.img.height as i64;
    for y in 0..h as i64 {
        let sy = y + oy;
        if sy < 0 || sy >= bh {
            continue;
        }
        for x in 0..w as i64 {
            let sx = x + ox;
            if sx < 0 || sx >= bw {
                continue;
            }
            let px = buf.img.data[(sy * bw + sx) as usize];
            let a = px[3].clamp(0.0, 1.0);
            let (r, g, b) = if a > 1e-6 {
                ((px[0] / a).clamp(0.0, 1.0), (px[1] / a).clamp(0.0, 1.0), (px[2] / a).clamp(0.0, 1.0))
            } else {
                (0.0, 0.0, 0.0)
            };
            let idx = (y as usize * w as usize + x as usize) * 4;
            out[idx] = (r * 255.0 + 0.5) as u8;
            out[idx + 1] = (g * 255.0 + 0.5) as u8;
            out[idx + 2] = (b * 255.0 + 0.5) as u8;
            out[idx + 3] = (a * 255.0 + 0.5) as u8;
        }
    }
    out
}

fn b64_encode(data: &[u8]) -> String {
    const TABLE: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut out = String::with_capacity(data.len().div_ceil(3) * 4);
    let mut i = 0;
    while i + 3 <= data.len() {
        let n = ((data[i] as u32) << 16) | ((data[i + 1] as u32) << 8) | (data[i + 2] as u32);
        out.push(TABLE[((n >> 18) & 63) as usize] as char);
        out.push(TABLE[((n >> 12) & 63) as usize] as char);
        out.push(TABLE[((n >> 6) & 63) as usize] as char);
        out.push(TABLE[(n & 63) as usize] as char);
        i += 3;
    }
    let rem = data.len() - i;
    if rem == 1 {
        let n = (data[i] as u32) << 16;
        out.push(TABLE[((n >> 18) & 63) as usize] as char);
        out.push(TABLE[((n >> 12) & 63) as usize] as char);
        out.push('=');
        out.push('=');
    } else if rem == 2 {
        let n = ((data[i] as u32) << 16) | ((data[i + 1] as u32) << 8);
        out.push(TABLE[((n >> 18) & 63) as usize] as char);
        out.push(TABLE[((n >> 12) & 63) as usize] as char);
        out.push(TABLE[((n >> 6) & 63) as usize] as char);
        out.push('=');
    }
    out
}

fn b64_val(c: u8) -> Option<u32> {
    match c {
        b'A'..=b'Z' => Some((c - b'A') as u32),
        b'a'..=b'z' => Some((c - b'a' + 26) as u32),
        b'0'..=b'9' => Some((c - b'0' + 52) as u32),
        b'+' => Some(62),
        b'/' => Some(63),
        _ => None,
    }
}

fn b64_decode(s: &str) -> Result<Vec<u8>, String> {
    let bytes: Vec<u8> = s.bytes().filter(|b| !b.is_ascii_whitespace()).collect();
    if bytes.len() % 4 != 0 {
        return Err("invalid base64 length".to_string());
    }
    let mut out = Vec::with_capacity((bytes.len() / 4) * 3);
    for chunk in bytes.chunks_exact(4) {
        let a = b64_val(chunk[0]).ok_or_else(|| "invalid base64 char".to_string())?;
        let b = b64_val(chunk[1]).ok_or_else(|| "invalid base64 char".to_string())?;
        let pad2 = chunk[2] == b'=';
        let pad3 = chunk[3] == b'=';
        let c = if pad2 { 0 } else { b64_val(chunk[2]).ok_or_else(|| "invalid base64 char".to_string())? };
        let d = if pad3 { 0 } else { b64_val(chunk[3]).ok_or_else(|| "invalid base64 char".to_string())? };
        let n = (a << 18) | (b << 12) | (c << 6) | d;
        out.push(((n >> 16) & 0xFF) as u8);
        if !pad2 {
            out.push(((n >> 8) & 0xFF) as u8);
        }
        if !pad3 {
            out.push((n & 0xFF) as u8);
        }
    }
    Ok(out)
}

fn handle(req: Request) -> (Response, bool) {
    match req.op.as_str() {
        "ping" => (
            Response {
                ok: true,
                protocol: Some(PROTOCOL_VERSION),
                name: Some("ec-helper".to_string()),
                error: None,
                width: None,
                height: None,
                pixels: None,
                effects: None,
            },
            false,
        ),
        "quit" => (
            Response {
                ok: true,
                protocol: None,
                name: None,
                error: None,
                width: None,
                height: None,
                pixels: None,
                effects: None,
            },
            true,
        ),
        "scan" => {
            let effects: Vec<EffectManifestOut> = registry()
                .iter()
                .filter(|s| s.category != "Audio" && s.category != "Obsolete")
                .map(manifest_from_spec)
                .collect();
            (
                Response {
                    ok: true,
                    protocol: None,
                    name: None,
                    error: None,
                    width: None,
                    height: None,
                    pixels: None,
                    effects: Some(effects),
                },
                false,
            )
        }
        "load" => match resolve_spec(&req.id, &req.path) {
            Some(spec) => (
                Response {
                    ok: true,
                    protocol: None,
                    name: None,
                    error: None,
                    width: None,
                    height: None,
                    pixels: None,
                    effects: Some(vec![manifest_from_spec(spec)]),
                },
                false,
            ),
            None => (Response::err(format!("effect not found: id='{}' path='{}'", req.id, req.path)), false),
        },
        "render" => {
            let Some(spec) = resolve_spec(&req.id, &req.path) else {
                return (Response::err(format!("effect not found: id='{}' path='{}'", req.id, req.path)), false);
            };
            if req.width == 0 || req.height == 0 {
                return (Response::err("invalid dimensions"), false);
            }
            let expected_len = req.width as usize * req.height as usize * 4;
            let raw = match b64_decode(&req.pixels) {
                Ok(b) if b.len() == expected_len => b,
                Ok(b) => return (Response::err(format!("pixel length mismatch: got {} want {}", b.len(), expected_len)), false),
                Err(e) => return (Response::err(e), false),
            };

            let w = req.width;
            let h = req.height;
            let params = build_params(spec, &req.params, f64::from(w), f64::from(h));
            let in_buf = Buf {
                img: rgba8_to_image(&raw, w, h),
                offset: [0.0, 0.0],
                scale: 1.0,
            };
            let env = EffectEnv {
                comp_time: req.time,
                frame_rate: if req.fps > 0.0 { req.fps } else { 60.0 },
                ..EffectEnv::default()
            };
            let ctx = EffectCtx {
                params: &params,
                time: req.time,
                layer_size: [f64::from(w), f64::from(h)],
                seed: req.instance as u32,
                adjustment: false,
                env,
            };

            let rendered = panic::catch_unwind(AssertUnwindSafe(|| (spec.render)(&ctx, in_buf)));
            match rendered {
                Ok(out_buf) => {
                    let out_bytes = buf_to_rgba8(&out_buf, w, h);
                    (
                        Response {
                            ok: true,
                            protocol: None,
                            name: None,
                            error: None,
                            width: Some(w),
                            height: Some(h),
                            pixels: Some(b64_encode(&out_bytes)),
                            effects: None,
                        },
                        false,
                    )
                }
                Err(_) => (Response::err(format!("effect '{}' panicked during render", spec.id)), false),
            }
        }
        other => (Response::err(format!("unsupported op: {other}")), false),
    }
}

fn main() {
    let stdin = io::stdin();
    let stdout = io::stdout();
    let mut reader = BufReader::new(stdin.lock());
    let mut writer = stdout.lock();
    let mut line = String::new();

    loop {
        line.clear();
        match reader.read_line(&mut line) {
            Ok(0) => break,
            Ok(_) => {}
            Err(_) => break,
        }
        let trimmed = line.trim();
        if trimmed.is_empty() {
            continue;
        }
        let (resp, should_quit) = match serde_json::from_str::<Request>(trimmed) {
            Ok(req) => handle(req),
            Err(e) => (Response::err(format!("bad json: {e}")), false),
        };
        if let Ok(encoded) = serde_json::to_string(&resp) {
            let _ = writer.write_all(encoded.as_bytes());
            let _ = writer.write_all(b"\n");
            let _ = writer.flush();
        }
        if should_quit {
            break;
        }
    }
}
