package engine

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/dop251/goja"
)

// globalCHOPSnapshot stores the latest lock-free CHOP node channel snapshot published
// by the Live DAG evaluator so `goja` expressions can call `chop(nodeName, channel)`
// on the hot render path with zero mutex locking and zero I/O.
var globalCHOPSnapshot atomic.Value // stores map[string]map[string]float64

// SetGlobalCHOPSnapshot atomically publishes a new read-only CHOP channel snapshot.
func SetGlobalCHOPSnapshot(snap map[string]map[string]float64) {
	if snap == nil {
		snap = map[string]map[string]float64{}
	}
	globalCHOPSnapshot.Store(snap)
}

// GetGlobalCHOPValue reads a live CHOP channel value with zero locking.
func GetGlobalCHOPValue(nodeName, channel string) float64 {
	v := globalCHOPSnapshot.Load()
	if v == nil {
		return 0
	}
	snap, ok := v.(map[string]map[string]float64)
	if !ok {
		return 0
	}
	chMap, ok := snap[nodeName]
	if !ok {
		for k, m := range snap {
			if strings.EqualFold(k, nodeName) {
				chMap = m
				ok = true
				break
			}
		}
		if !ok {
			return 0
		}
	}
	if val, exists := chMap[channel]; exists {
		return val
	}
	if channel == "" {
		if val, exists := chMap["out"]; exists {
			return val
		}
	}
	return 0
}

// ExprLayerRef exposes another layer's evaluated properties to expressions (thisComp.layer(...)).
type ExprLayerRef struct {
	Name        string
	Index       int
	InPoint     float64
	OutPoint    float64
	Width       float64
	Height      float64
	PosX        float64
	PosY        float64
	PosZ        float64
	Scale       float64
	Rotation    float64
	Opacity     float64
	AnchorX     float64
	AnchorY     float64
	Effects     map[string]map[string]float64
}

// ExprContext supplies complete composition, layer, property, and effect context to JS expressions.
type ExprContext struct {
	Time       float64
	Frame      int
	FPS        float64
	Value      float64
	Index      int
	LayerName  string
	CompName   string
	Width      float64
	Height     float64
	Duration   float64
	CompDur    float64
	InPoint    float64
	OutPoint   float64
	NumLayers  int
	Param      *ParamSpec
	Seed       int
	LayerRef   *ExprLayerRef
	AllLayers  []ExprLayerRef
}

const exprPreludeJS = `
var __ctx = null;
var __seed = 1;
var __timelessSeed = false;

function __mulberry32(a) {
	a |= 0;
	a = (a + 0x6D2B79F5) | 0;
	var t = Math.imul(a ^ (a >>> 15), 1 | a);
	t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
	return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
}

function __nextRand() {
	__seed = (__seed + 0x9E3779B9) | 0;
	return __mulberry32(__seed);
}

function seedRandom(seed, timeless) {
	__timelessSeed = !!timeless;
	var s = Math.floor(Number(seed) || 0);
	if (!__timelessSeed && __ctx) {
		s = (s + Math.floor(__ctx.time * 1000)) | 0;
	}
	__seed = s;
}

function random(minVal, maxVal) {
	if (arguments.length === 0) return __nextRand();
	if (arguments.length === 1) {
		if (Array.isArray(minVal)) {
			return minVal.map(function(v) { return __nextRand() * v; });
		}
		return __nextRand() * Number(minVal);
	}
	if (Array.isArray(minVal) && Array.isArray(maxVal)) {
		return minVal.map(function(v, i) {
			var hi = i < maxVal.length ? maxVal[i] : v;
			return v + __nextRand() * (hi - v);
		});
	}
	var lo = Number(minVal), hi = Number(maxVal);
	return lo + __nextRand() * (hi - lo);
}

function gaussRandom(minVal, maxVal) {
	var sum = 0;
	for (var i = 0; i < 6; i++) sum += __nextRand();
	var g = sum / 6.0;
	if (arguments.length === 0) return g;
	if (arguments.length === 1) {
		if (Array.isArray(minVal)) return minVal.map(function(v) { return g * v; });
		return g * Number(minVal);
	}
	if (Array.isArray(minVal) && Array.isArray(maxVal)) {
		return minVal.map(function(v, i) {
			var hi = i < maxVal.length ? maxVal[i] : v;
			return v + g * (hi - v);
		});
	}
	return Number(minVal) + g * (Number(maxVal) - Number(minVal));
}

function __hash1(n) {
	var x = Math.sin(n * 127.1 + 311.7) * 43758.5453123;
	return x - Math.floor(x);
}

function __noise1D(x) {
	var xi = Math.floor(x);
	var f = x - xi;
	var u = f * f * (3.0 - 2.0 * f);
	return (__hash1(xi) + (__hash1(xi + 1) - __hash1(xi)) * u) * 2.0 - 1.0;
}

function noise(val) {
	if (Array.isArray(val)) {
		var acc = 0;
		for (var i = 0; i < val.length; i++) acc += Number(val[i] || 0) * (1.0 + i * 31.7);
		return __noise1D(acc);
	}
	return __noise1D(Number(val) || 0);
}

function degreesToRadians(deg) { return Number(deg) * Math.PI / 180.0; }
function radiansToDegrees(rad) { return Number(rad) * 180.0 / Math.PI; }

function __vecBin(a, b, fn) {
	var aArr = Array.isArray(a), bArr = Array.isArray(b);
	if (!aArr && !bArr) return fn(Number(a), Number(b));
	if (aArr && bArr) {
		var n = Math.max(a.length, b.length), out = new Array(n);
		for (var i = 0; i < n; i++) out[i] = fn(Number(a[i] || 0), Number(b[i] || 0));
		return out;
	}
	if (aArr) return a.map(function(v) { return fn(Number(v), Number(b)); });
	return b.map(function(v) { return fn(Number(a), Number(v)); });
}

function add(a, b) { return __vecBin(a, b, function(x, y) { return x + y; }); }
function sub(a, b) { return __vecBin(a, b, function(x, y) { return x - y; }); }
function mul(a, b) { return __vecBin(a, b, function(x, y) { return x * y; }); }
function div(a, b) { return __vecBin(a, b, function(x, y) { return y === 0 ? 0 : x / y; }); }

function clamp(v, lo, hi) {
	if (Array.isArray(v)) {
		return v.map(function(x, i) {
			var l = Array.isArray(lo) ? Number(lo[i] || 0) : Number(lo);
			var h = Array.isArray(hi) ? Number(hi[i] || 0) : Number(hi);
			return x < l ? l : (x > h ? h : x);
		});
	}
	v = Number(v); lo = Number(lo); hi = Number(hi);
	return v < lo ? lo : (v > hi ? hi : v);
}

function dot(a, b) {
	var n = Math.min(a.length, b.length), s = 0;
	for (var i = 0; i < n; i++) s += Number(a[i] || 0) * Number(b[i] || 0);
	return s;
}

function cross(a, b) {
	var ax = Number(a[0] || 0), ay = Number(a[1] || 0), az = Number(a[2] || 0);
	var bx = Number(b[0] || 0), by = Number(b[1] || 0), bz = Number(b[2] || 0);
	return [ay * bz - az * by, az * bx - ax * bz, ax * by - ay * bx];
}

function length(a, b) {
	if (arguments.length >= 2) a = sub(a, b);
	if (!Array.isArray(a)) return Math.abs(Number(a));
	var s = 0;
	for (var i = 0; i < a.length; i++) s += a[i] * a[i];
	return Math.sqrt(s);
}

function normalize(a) {
	var l = length(a);
	if (l === 0) return Array.isArray(a) ? a.map(function() { return 0; }) : 0;
	return div(a, l);
}

function lookAt(fromPt, atPt) {
	var d = sub(atPt, fromPt);
	var dx = Number(d[0] || 0), dy = Number(d[1] || 0), dz = Number(d[2] || 0);
	var yaw = radiansToDegrees(Math.atan2(dx, dz));
	var pitch = radiansToDegrees(-Math.atan2(dy, Math.sqrt(dx * dx + dz * dz)));
	return [pitch, yaw, 0];
}

function __interp(t, tMin, tMax, v1, v2, mode) {
	if (arguments.length === 4) {
		v2 = v1; v1 = tMax; tMax = 1; tMin = 0;
	}
	var span = tMax - tMin;
	var u = span === 0 ? 0 : (t - tMin) / span;
	if (u < 0) u = 0;
	if (u > 1) u = 1;
	if (mode === 1) u = u * u * (3 - 2 * u);
	else if (mode === 2) u = u * u;
	else if (mode === 3) u = 1 - (1 - u) * (1 - u);
	return __vecBin(v1, v2, function(a, b) { return a + (b - a) * u; });
}

function linear(t, a, b, c, d) {
	if (arguments.length === 3) return __interp(t, 0, 1, a, b, 0);
	return __interp(t, a, b, c, d, 0);
}
function ease(t, a, b, c, d) {
	if (arguments.length === 3) return __interp(t, 0, 1, a, b, 1);
	return __interp(t, a, b, c, d, 1);
}
function easeIn(t, a, b, c, d) {
	if (arguments.length === 3) return __interp(t, 0, 1, a, b, 2);
	return __interp(t, a, b, c, d, 2);
}
function easeOut(t, a, b, c, d) {
	if (arguments.length === 3) return __interp(t, 0, 1, a, b, 3);
	return __interp(t, a, b, c, d, 3);
}

function hexToRgb(hex) {
	var s = String(hex || "000000").replace(/^#/, "");
	if (s.length === 3) s = s[0]+s[0]+s[1]+s[1]+s[2]+s[2];
	var n = parseInt(s, 16) || 0;
	return [((n >> 16) & 255) / 255, ((n >> 8) & 255) / 255, (n & 255) / 255, 1];
}

function rgbToHsl(rgba) {
	var r = Number(rgba[0] || 0), g = Number(rgba[1] || 0), b = Number(rgba[2] || 0), a = rgba.length > 3 ? Number(rgba[3]) : 1;
	var mx = Math.max(r, g, b), mn = Math.min(r, g, b), h = 0, s = 0, l = (mx + mn) / 2;
	if (mx !== mn) {
		var d = mx - mn;
		s = l > 0.5 ? d / (2 - mx - mn) : d / (mx + mn);
		if (mx === r) h = (g - b) / d + (g < b ? 6 : 0);
		else if (mx === g) h = (b - r) / d + 2;
		else h = (r - g) / d + 4;
		h /= 6;
	}
	return [h, s, l, a];
}

function hslToRgb(hsla) {
	var h = Number(hsla[0] || 0), s = Number(hsla[1] || 0), l = Number(hsla[2] || 0), a = hsla.length > 3 ? Number(hsla[3]) : 1;
	function hue2rgb(p, q, t) {
		if (t < 0) t += 1;
		if (t > 1) t -= 1;
		if (t < 1/6) return p + (q - p) * 6 * t;
		if (t < 1/2) return q;
		if (t < 2/3) return p + (q - p) * (2/3 - t) * 6;
		return p;
	}
	var r, g, b;
	if (s === 0) { r = g = b = l; }
	else {
		var q = l < 0.5 ? l * (1 + s) : l + s - l * s;
		var p = 2 * l - q;
		r = hue2rgb(p, q, h + 1/3);
		g = hue2rgb(p, q, h);
		b = hue2rgb(p, q, h - 1/3);
	}
	return [r, g, b, a];
}

function timeToFrames(t, f) {
	var tt = (t === undefined) ? time : Number(t);
	var ff = (f === undefined) ? (1.0 / (__ctx ? __ctx.fps : 60)) : Number(f);
	return Math.floor(tt / (ff > 0 ? ff : 1/60) + 1e-6);
}

function framesToTime(fr, f) {
	var ff = (f === undefined) ? (1.0 / (__ctx ? __ctx.fps : 60)) : Number(f);
	return Number(fr || 0) * (ff > 0 ? ff : 1/60);
}

function timeToTimecode(t, tb) {
	var tt = (t === undefined) ? time : Number(t);
	var rate = (tb === undefined) ? (__ctx ? __ctx.fps : 60) : Number(tb);
	if (rate <= 0) rate = 60;
	var neg = tt < 0;
	if (neg) tt = -tt;
	var totalF = Math.floor(tt * rate + 1e-6);
	var fr = totalF % Math.round(rate);
	var totalS = Math.floor(totalF / Math.round(rate));
	var sec = totalS % 60;
	var mins = Math.floor(totalS / 60) % 60;
	var hrs = Math.floor(totalS / 3600);
	function p2(n) { return n < 10 ? "0" + n : "" + n; }
	return (neg ? "-" : "") + p2(hrs) + ":" + p2(mins) + ":" + p2(sec) + ":" + p2(fr);
}
var timeToCurrentFormat = timeToTimecode;

function posterizeTime(pfps) {
	var f = Number(pfps);
	if (f > 0 && __ctx) {
		var qt = Math.floor(__ctx.time * f) / f;
		__ctx.setTime(qt);
		time = qt;
		frame = Math.round(qt * __ctx.fps);
		value = __ctx.valueAtTime(qt);
		thisProperty.value = value;
	}
}

function wiggle(freq, amp, octaves, ampMult, t) {
	freq = Number(freq) || 1;
	amp = Number(amp) || 0;
	octaves = Math.max(1, Math.min(8, Math.floor(octaves || 1)));
	ampMult = (ampMult === undefined) ? 0.5 : Number(ampMult);
	var tt = (t === undefined) ? time : Number(t);
	var base = __ctx ? __ctx.valueAtTime(tt) : value;
	var sum = 0, curAmp = amp, curFreq = freq;
	var seedOff = __ctx ? (__ctx.seed * 0.173) : 0;
	for (var i = 0; i < octaves; i++) {
		sum += __noise1D(tt * curFreq + seedOff + i * 19.37) * curAmp;
		curFreq *= 2.0;
		curAmp *= ampMult;
	}
	return base + sum;
}

function temporalWiggle(freq, amp, octaves, ampMult, t) {
	var tt = (t === undefined) ? time : Number(t);
	var dt = wiggle(freq, amp, octaves, ampMult, tt) - (__ctx ? __ctx.valueAtTime(tt) : value);
	return __ctx ? __ctx.valueAtTime(tt + dt) : value;
}

function smooth(width, samples, t) {
	width = (width === undefined) ? 0.2 : Number(width);
	samples = Math.max(1, Math.min(25, Math.floor(samples || 5)));
	var tt = (t === undefined) ? time : Number(t);
	if (!__ctx || samples <= 1 || width <= 0) return value;
	var sum = 0;
	for (var i = 0; i < samples; i++) {
		var off = -width * 0.5 + width * (i / (samples - 1));
		sum += __ctx.valueAtTime(tt + off);
	}
	return sum / samples;
}

function valueAtTime(t) { return __ctx ? __ctx.valueAtTime(Number(t)) : value; }
function velocityAtTime(t) { return __ctx ? __ctx.velocityAtTime(Number(t)) : 0; }
function speedAtTime(t) { return Math.abs(velocityAtTime(t)); }
function key(n) { return __ctx ? __ctx.key(Math.floor(Number(n))) : { value: value, time: 0, index: 1 }; }
function nearestKey(t) { return __ctx ? __ctx.nearestKey(Number(t)) : { value: value, time: 0, index: 1 }; }
function loopOut(type, numKeyframes) { return __ctx ? __ctx.loopOut(String(type || "cycle"), Math.floor(Number(numKeyframes || 0)), false) : value; }
function loopIn(type, numKeyframes) { return __ctx ? __ctx.loopIn(String(type || "cycle"), Math.floor(Number(numKeyframes || 0)), false) : value; }
function loopOutDuration(type, dur) { return __ctx ? __ctx.loopOut(String(type || "cycle"), Number(dur || 0), true) : value; }
function loopInDuration(type, dur) { return __ctx ? __ctx.loopIn(String(type || "cycle"), Number(dur || 0), true) : value; }

function effect(name) {
	var eName = String(name || "");
	return function(paramName) {
		var pName = String(paramName || "");
		var v = __ctx ? __ctx.effectParam(eName, pName) : 0;
		var obj = Number(v);
		return v;
	};
}
`

var (
	preludeOnce sync.Once
	preludeProg *goja.Program
	vmPool      sync.Pool
)

func getCompiledPrelude() *goja.Program {
	preludeOnce.Do(func() {
		var err error
		preludeProg, err = goja.Compile("prelude.js", exprPreludeJS, false)
		if err != nil {
			panic("invalid expression prelude: " + err.Error())
		}
	})
	return preludeProg
}

func acquireExprVM() *goja.Runtime {
	if v := vmPool.Get(); v != nil {
		return v.(*goja.Runtime)
	}
	vm := goja.New()
	_, _ = vm.RunProgram(getCompiledPrelude())
	return vm
}

func releaseExprVM(vm *goja.Runtime) {
	if vm != nil {
		vmPool.Put(vm)
	}
}

type exprHostBridge struct {
	ctx ExprContext
}

func (b *exprHostBridge) evalAtTime(t float64) float64 {
	if b.ctx.Param == nil {
		return b.ctx.Value
	}
	f := int(math.Round((t - b.ctx.InPoint) * b.ctx.FPS))
	return EvalParam(b.ctx.Param, f)
}

func (b *exprHostBridge) velocityAtTime(t float64) float64 {
	dt := 1.0 / math.Max(1.0, b.ctx.FPS)
	v0 := b.evalAtTime(t - dt*0.5)
	v1 := b.evalAtTime(t + dt*0.5)
	return (v1 - v0) / dt
}

func (b *exprHostBridge) keyObj(idx1 int) map[string]any {
	p := b.ctx.Param
	if p == nil || len(p.Keyframes) == 0 {
		return map[string]any{"value": b.ctx.Value, "time": b.ctx.InPoint, "index": 1}
	}
	if idx1 < 1 {
		idx1 = 1
	}
	if idx1 > len(p.Keyframes) {
		idx1 = len(p.Keyframes)
	}
	kf := p.Keyframes[idx1-1]
	return map[string]any{
		"value": kf.Value,
		"time":  b.ctx.InPoint + float64(kf.Frame)/b.ctx.FPS,
		"index": idx1,
	}
}

func (b *exprHostBridge) nearestKeyObj(t float64) map[string]any {
	p := b.ctx.Param
	if p == nil || len(p.Keyframes) == 0 {
		return map[string]any{"value": b.ctx.Value, "time": b.ctx.InPoint, "index": 1}
	}
	best := 0
	bestD := math.MaxFloat64
	for i, kf := range p.Keyframes {
		kt := b.ctx.InPoint + float64(kf.Frame)/b.ctx.FPS
		if d := math.Abs(t - kt); d < bestD {
			bestD = d
			best = i
		}
	}
	kf := p.Keyframes[best]
	return map[string]any{
		"value": kf.Value,
		"time":  b.ctx.InPoint + float64(kf.Frame)/b.ctx.FPS,
		"index": best + 1,
	}
}

func (b *exprHostBridge) loopOut(mode string, countOrDur float64, byDuration bool) float64 {
	p := b.ctx.Param
	if p == nil || len(p.Keyframes) < 2 {
		return b.ctx.Value
	}
	kfs := p.Keyframes
	lastKF := kfs[len(kfs)-1]
	startIdx := 0
	if !byDuration && countOrDur > 0 {
		n := int(countOrDur)
		if len(kfs)-1-n > 0 {
			startIdx = len(kfs) - 1 - n
		}
	}
	firstFrame := float64(kfs[startIdx].Frame)
	lastFrame := float64(lastKF.Frame)
	if byDuration && countOrDur > 0 {
		firstFrame = math.Max(float64(kfs[0].Frame), lastFrame-countOrDur*b.ctx.FPS)
	}
	span := lastFrame - firstFrame
	localF := float64(b.ctx.Frame)
	if localF <= lastFrame || span <= 0 {
		return b.ctx.Value
	}
	elapsed := localF - lastFrame
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "pingpong":
		cycle := int(math.Floor(elapsed / span))
		rem := math.Mod(elapsed, span)
		var mapped float64
		if cycle%2 == 0 {
			mapped = lastFrame - rem
		} else {
			mapped = firstFrame + rem
		}
		return EvalParam(p, int(math.Round(mapped)))
	case "offset":
		cycles := math.Floor(elapsed/span) + 1
		rem := math.Mod(elapsed, span)
		delta := lastKF.Value - EvalParam(p, int(math.Round(firstFrame)))
		return EvalParam(p, int(math.Round(firstFrame+rem))) + delta*cycles
	case "continue":
		if len(kfs) >= 2 {
			prev := kfs[len(kfs)-2]
			df := float64(lastKF.Frame - prev.Frame)
			if df > 0 {
				vel := (lastKF.Value - prev.Value) / df
				return lastKF.Value + vel*elapsed
			}
		}
		return lastKF.Value
	default: // "cycle"
		rem := math.Mod(elapsed, span)
		return EvalParam(p, int(math.Round(firstFrame+rem)))
	}
}

func (b *exprHostBridge) loopIn(mode string, countOrDur float64, byDuration bool) float64 {
	p := b.ctx.Param
	if p == nil || len(p.Keyframes) < 2 {
		return b.ctx.Value
	}
	kfs := p.Keyframes
	firstKF := kfs[0]
	endIdx := len(kfs) - 1
	if !byDuration && countOrDur > 0 {
		n := int(countOrDur)
		if n < endIdx {
			endIdx = n
		}
	}
	firstFrame := float64(firstKF.Frame)
	lastFrame := float64(kfs[endIdx].Frame)
	if byDuration && countOrDur > 0 {
		lastFrame = math.Min(float64(kfs[len(kfs)-1].Frame), firstFrame+countOrDur*b.ctx.FPS)
	}
	span := lastFrame - firstFrame
	localF := float64(b.ctx.Frame)
	if localF >= firstFrame || span <= 0 {
		return b.ctx.Value
	}
	before := firstFrame - localF
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "pingpong":
		cycle := int(math.Floor(before / span))
		rem := math.Mod(before, span)
		var mapped float64
		if cycle%2 == 0 {
			mapped = firstFrame + rem
		} else {
			mapped = lastFrame - rem
		}
		return EvalParam(p, int(math.Round(mapped)))
	case "offset":
		cycles := math.Floor(before/span) + 1
		rem := math.Mod(before, span)
		delta := EvalParam(p, int(math.Round(lastFrame))) - firstKF.Value
		return EvalParam(p, int(math.Round(lastFrame-rem))) - delta*cycles
	case "continue":
		if len(kfs) >= 2 {
			nxt := kfs[1]
			df := float64(nxt.Frame - firstKF.Frame)
			if df > 0 {
				vel := (nxt.Value - firstKF.Value) / df
				return firstKF.Value - vel*before
			}
		}
		return firstKF.Value
	default: // "cycle"
		rem := math.Mod(before, span)
		return EvalParam(p, int(math.Round(lastFrame-rem)))
	}
}

func lookupEffectParam(lr *ExprLayerRef, effName, paramName string) float64 {
	if lr == nil || len(lr.Effects) == 0 {
		return 0
	}
	el := strings.ToLower(strings.TrimSpace(effName))
	pl := strings.ToLower(strings.TrimSpace(paramName))
	for name, params := range lr.Effects {
		if strings.ToLower(name) == el || strings.Contains(strings.ToLower(name), el) {
			if v, ok := params[pl]; ok {
				return v
			}
			for pk, pv := range params {
				if strings.ToLower(pk) == pl || strings.Contains(strings.ToLower(pk), pl) {
					return pv
				}
			}
		}
	}
	return 0
}

func makeLayerJSObject(lr *ExprLayerRef) map[string]any {
	if lr == nil {
		lr = &ExprLayerRef{Index: 1, Scale: 1, Opacity: 1}
	}
	transform := map[string]any{
		"position":    []float64{lr.PosX, lr.PosY, lr.PosZ},
		"scale":       []float64{lr.Scale * 100, lr.Scale * 100},
		"rotation":    lr.Rotation,
		"opacity":     lr.Opacity * 100,
		"anchorPoint": []float64{lr.AnchorX, lr.AnchorY},
	}
	return map[string]any{
		"name":        lr.Name,
		"index":       lr.Index,
		"inPoint":     lr.InPoint,
		"outPoint":    lr.OutPoint,
		"width":       lr.Width,
		"height":      lr.Height,
		"position":    transform["position"],
		"scale":       transform["scale"],
		"rotation":    lr.Rotation,
		"opacity":     lr.Opacity * 100,
		"anchorPoint": transform["anchorPoint"],
		"transform":   transform,
		"effect": func(name string) func(string) float64 {
			return func(param string) float64 {
				return lookupEffectParam(lr, name, param)
			}
		},
	}
}

// EvalExpression evaluates a full JavaScript + motion expression script using Goja (Zero-CGO).
// Supports var/let/const, if/else, loops, functions, arrays/vectors, Math.*, wiggle, loopOut/loopIn,
// linear/ease/easeIn/easeOut, posterizeTime, seedRandom/random/gaussRandom/noise, rgbToHsl/hslToRgb/hexToRgb,
// timeToFrames/framesToTime/timeToTimecode, thisComp, thisLayer, thisProperty, and effect(name)(param).
func EvalExpression(src string, ctx ExprContext) (float64, error) {
	src = strings.TrimSpace(src)
	if src == "" {
		return ctx.Value, nil
	}
	if ctx.FPS <= 0 {
		ctx.FPS = 60
	}
	if ctx.Width <= 0 {
		ctx.Width = 1920
	}
	if ctx.Height <= 0 {
		ctx.Height = 1080
	}
	if ctx.CompDur <= 0 {
		ctx.CompDur = ctx.Duration
	}

	vm := acquireExprVM()
	defer releaseExprVM(vm)

	bridge := &exprHostBridge{ctx: ctx}
	numKeys := 0
	if ctx.Param != nil {
		numKeys = len(ctx.Param.Keyframes)
	}
	vel := bridge.velocityAtTime(ctx.Time)

	hostObj := map[string]any{
		"time":           ctx.Time,
		"fps":            ctx.FPS,
		"seed":           ctx.Seed,
		"setTime":        func(t float64) { bridge.ctx.Time = t; bridge.ctx.Frame = int(math.Round((t - bridge.ctx.InPoint) * bridge.ctx.FPS)) },
		"valueAtTime":    bridge.evalAtTime,
		"velocityAtTime": bridge.velocityAtTime,
		"key":            bridge.keyObj,
		"nearestKey":     bridge.nearestKeyObj,
		"loopOut":        bridge.loopOut,
		"loopIn":         bridge.loopIn,
		"effectParam": func(eName, pName string) float64 {
			return lookupEffectParam(ctx.LayerRef, eName, pName)
		},
	}

	thisProp := map[string]any{
		"value":          ctx.Value,
		"numKeys":        numKeys,
		"velocity":       vel,
		"speed":          math.Abs(vel),
		"valueAtTime":    bridge.evalAtTime,
		"velocityAtTime": bridge.velocityAtTime,
		"speedAtTime":    func(t float64) float64 { return math.Abs(bridge.velocityAtTime(t)) },
		"key":            bridge.keyObj,
		"nearestKey":     bridge.nearestKeyObj,
		"loopOut":        func(mode string, n float64) float64 { return bridge.loopOut(mode, n, false) },
		"loopIn":         func(mode string, n float64) float64 { return bridge.loopIn(mode, n, false) },
		"loopOutDuration": func(mode string, d float64) float64 { return bridge.loopOut(mode, d, true) },
		"loopInDuration":  func(mode string, d float64) float64 { return bridge.loopIn(mode, d, true) },
	}

	thisLayer := makeLayerJSObject(ctx.LayerRef)
	if ctx.LayerRef == nil {
		thisLayer["name"] = ctx.LayerName
		thisLayer["index"] = ctx.Index
		thisLayer["inPoint"] = ctx.InPoint
		thisLayer["outPoint"] = ctx.OutPoint
		thisLayer["width"] = ctx.Width
		thisLayer["height"] = ctx.Height
	}

	thisComp := map[string]any{
		"name":          ctx.CompName,
		"width":         ctx.Width,
		"height":        ctx.Height,
		"duration":      ctx.CompDur,
		"frameDuration": 1.0 / ctx.FPS,
		"fps":           ctx.FPS,
		"numLayers":     ctx.NumLayers,
		"layer": func(ref any) map[string]any {
			switch v := ref.(type) {
			case int64:
				idx := int(v)
				for i := range ctx.AllLayers {
					if ctx.AllLayers[i].Index == idx {
						return makeLayerJSObject(&ctx.AllLayers[i])
					}
				}
			case float64:
				idx := int(v)
				for i := range ctx.AllLayers {
					if ctx.AllLayers[i].Index == idx {
						return makeLayerJSObject(&ctx.AllLayers[i])
					}
				}
			case string:
				for i := range ctx.AllLayers {
					if strings.EqualFold(ctx.AllLayers[i].Name, v) {
						return makeLayerJSObject(&ctx.AllLayers[i])
					}
				}
			}
			return makeLayerJSObject(nil)
		},
	}

	_ = vm.Set("__ctx", hostObj)
	_ = vm.Set("__seed", int32(ctx.Seed+int(ctx.Time*1000)))
	_ = vm.Set("__timelessSeed", false)
	_ = vm.Set("time", ctx.Time)
	_ = vm.Set("frame", ctx.Frame)
	_ = vm.Set("fps", ctx.FPS)
	_ = vm.Set("value", ctx.Value)
	_ = vm.Set("index", ctx.Index)
	_ = vm.Set("width", ctx.Width)
	_ = vm.Set("height", ctx.Height)
	_ = vm.Set("duration", ctx.Duration)
	_ = vm.Set("inPoint", ctx.InPoint)
	_ = vm.Set("outPoint", ctx.OutPoint)
	_ = vm.Set("numKeys", numKeys)
	_ = vm.Set("velocity", vel)
	_ = vm.Set("speed", math.Abs(vel))
	_ = vm.Set("thisProperty", thisProp)
	_ = vm.Set("thisLayer", thisLayer)
	_ = vm.Set("thisComp", thisComp)
	_ = vm.Set("chop", func(nodeName, channel string) float64 {
		return GetGlobalCHOPValue(nodeName, channel)
	})

	val, err := vm.RunString(src)
	if err != nil {
		return ctx.Value, err
	}
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return ctx.Value, nil
	}

	// If expression returned an array/vector (e.g. [100, 200]), extract component 0 cleanly
	if obj := val.ToObject(vm); obj != nil && obj.ClassName() == "Array" {
		if el := obj.Get("0"); el != nil && !goja.IsUndefined(el) {
			f := el.ToFloat()
			if !math.IsNaN(f) && !math.IsInf(f, 0) {
				return f, nil
			}
		}
	}

	f := val.ToFloat()
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return ctx.Value, fmt.Errorf("expression did not evaluate to a finite number")
	}
	return f, nil
}
