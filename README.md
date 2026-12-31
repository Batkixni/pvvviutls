<p align="center">
  <img src="docs/icon.png" alt="PVVVIUTLS" width="160" height="160" />
</p>

<h1 align="center">PVVVIUTLS</h1>

<p align="center">
  <a href="README.md"><strong>English</strong></a> &nbsp;·&nbsp;
  <a href="README.zh-TW.md">繁體中文</a> &nbsp;·&nbsp;
  <a href="README.ja.md">日本語</a> &nbsp;·&nbsp;
  <a href="https://github.com/Batkixni/pvvviutls/releases">Releases</a> &nbsp;·&nbsp;
  <a href="DESIGN.md">Design System</a>
</p>

<p align="center">
  <a href="https://github.com/Batkixni/pvvviutls/stargazers"><img src="https://shieldcn.dev/github/stars/Batkixni/pvvviutls.svg?variant=secondary" alt="GitHub Stars" /></a>
  <img src="https://shieldcn.dev/badge/Version-alpha0.2-60CDFF.svg" alt="alpha0.2" />
  <img src="https://shieldcn.dev/badge/Go-1.24+_Zero--CGO-00ADD8.svg" alt="Go 1.24+ Zero-CGO" />
  <img src="https://shieldcn.dev/badge/UI-MyGo_Fluent_2-60CDFF.svg" alt="MyGo Native UI" />
  <img src="https://shieldcn.dev/badge/Platform-Windows_11_x64-3F3F46.svg" alt="Windows 11 x64" />
  <a href="LICENSE"><img src="https://shieldcn.dev/badge/License-MPL--2.0-F59E0B.svg" alt="MPL-2.0 License" /></a>
</p>

<p align="center">
  <strong>Open-source, Zero-CGO native Windows 11 unified canvas for motion graphics, real-time visual patching, broadcast overlays, and projection mapping — built with Go + MyGo.</strong><br/>
  Zero Electron. Zero CGO. Zero telemetry. Crash-isolated out-of-process workers for `.aex`, OpenFX, 286 CC effects, Web Sources, Lua, and AviUtl2.
</p>

<p align="center">
  <img src="docs/preview.png" alt="PVVVIUTLS Workspace Preview" width="100%" />
</p>

---

## What's New in `alpha0.2`

- **Dual-Mode Architecture (`Studio` + `Live`)**: Switch seamlessly between deterministic Pull-model Timeline editing (`Studio`) and 60Hz Push-model live visuals (`Live`) via the standalone **Mode Bar** — with independent window memory, `MasterClock` + Tap Tempo, and a live `ms / 16.6ms` frame-budget HUD.
- **Unified Live Graph & Comp Parameter Exposure**: Click **`Expose to Live`** on any layer property to expose text, colors, numbers, triggers, or `media` sockets; drag multiple independent instances of the same Comp into **Live Graph** with per-instance Overrides, Ping-Pong **`Feedback`**, **`HLSL / ISF Shader`** hot-reload (`shaders/`), **`Spout2`** zero-copy RGBA+Alpha I/O, **`Audio FFT`**, **`LFO`**, **`OSC / MIDI`**, **`Data Feed`**, `chop()` in `goja`, and portable `.pvv-rig` bundles.
- **Interactive Projection Mapping & Fullscreen Output**: Dedicated **Projection Mapping** editor (`Input Selection` crop + `Output Transform` 4-point Homography + multi-slice Gamma Soft-Edge Blending + calibration grid & test card) with **Per-Monitor DPI-Aware** fullscreen output and direct corner-pin dragging right on the projector display.
- **286 Bundled Open-Source CC Effects (`ec-helper.exe`)**: Pure-Rust crash-isolated worker powered by EffectCraft effects (MIT / Apache-2.0), ready to stack and keyframe out of the box alongside `.aex` and OpenFX plugins.
- **Web Source (`pvv-web.json`), PSD/PSB Hot-Reload & SVG Vector Import**: Drop HTML/CSS/Canvas/Three.js folders with transparent alpha + deterministic offline export (`window.pvv` JS bridge), import multi-layer `.psd` files with Clipping Masks & automatic `fsnotify` hot-reload that preserves keyframes, and import `.svg` paths.
- **Broadcast Middleware & Web Control Surface**: `In / Loop / Out` Cue state machine, built-in OBS WebSocket v5 Stinger cut integration, and a mobile/tablet **Web Control Surface** at `http://<IP>:47821/control`.
- **NLE Timeline Upgrades & Memory/GPU Optimization**: **Ripple Cut (`Q` / `W`)**, **Ripple Delete (`Shift+Del`)**, **Ripple Edit Mode**, **Magnetic Snapping (`Snap` / `Alt+S`)** with cyan guide line, dynamic `↔` trim-edge cursor, **GPU Hardware Decode/Encode** (`d3d11va`/`dxva2`/`cuda`, `h264_nvenc`/`h264_amf`/`h264_qsv`), automatic post-playback RAM release, and one-click **`RAM · Free`**.

---

## Core Highlights

### 1. 100% Native Performance (Zero Electron · Zero CGO)
- Compiled into a **Zero-CGO native Windows 11 binary** in **Go + [MyGo](https://github.com/egoist/mygo)** (`CGO_ENABLED=0`) rendered with Windows 11 **Fluent 2 / WinUI 3** and native DWM **Mica / Mica Alt / Acrylic** translucency.
- Pooled allocation-free frame rendering (`FramePool`), bounded sliding-window **RAM Preview Cache** with automatic post-playback OS memory release, one-click **`RAM · Free`**, Proxy scaling (`Full` / `Half` / `Quarter`), and **GPU hardware video decode & H.264 encode**.
- All child workers (`ffmpeg`, `aex-helper`, `ofx-helper`, `ec-helper`, `web-helper`, `lua-helper`, `aviutl2-helper`) are bound to **Windows Job Objects (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`)** with `CREATE_NO_WINDOW` — zero orphan processes ever left behind.

### 2. Unified Live Graph (`Image` / `Signal`) & Comp Templates
- Pull any Composition into **Live Graph** as reusable instances with independent **Instance Overrides** (`ParamSchema`), while edits to the master Comp animate across all instances simultaneously.
- Exposing a `media` layer automatically spawns a dynamic **Image Input** socket on that Comp node for live compositing, feedback loops, shaders, or Spout feeds.
- Bridge real-time signals (`LFO`, `Audio FFT`, `OSC / MIDI`, `Data Feed`) directly into Timeline expressions via lock-free `chop(nodeName, channel)` in `goja`, or attach local **`Sub-Patch`** graphs to individual Studio layers.

### 3. Interactive Projection Mapping & Broadcast Output
- Open **`Mapping`** from the Mode Bar to crop source regions (`Input Selection`), corner-pin multiple warped surfaces (`Output Transform` 4-corner Homography), blend overlapping projectors (`Soft-Edge Gamma Blending`), and project full-bleed onto any external monitor with **Per-Monitor DPI Awareness**.
- Directly drag 4 corners on the physical projector wall (`G` Grid, `T` Test Card, `E` Edit Handles, `B` Blackout, `Esc` Close).
- Stream transparent RGBA+Alpha layers zero-latency via **Spout2**, trigger OBS scene cuts via built-in **OBS WebSocket v5**, and control exposed parameters + `TAKE`/`OFF` Cues from any phone/tablet at `http://<IP>:47821/control`.

### 4. NLE Timeline, Curve Editor & Design Ecosystem
- **Ripple Cut (`Q` / `W`)**, **Ripple Delete (`Shift+Del`)**, **Ripple Edit Mode**, **Magnetic Snapping (`Snap` / `Alt+S`)**, dynamic `↔` edge-hover trim cursor, Midpoints, Filter/Group/Camera/Adjustment layers, interactive **Bezier Curve Editor**, and **`Curves & Align`**.
- **PSD / PSB Import & Hot-Reload**: restores layer bounds, blend modes, groups/pre-comps, and Clipping Masks; saving edits in Photoshop/Affinity automatically swaps textures in place without breaking keyframes.
- **SVG Path Import**, **Web Source (`pvv-web.json`)**, **Lua (`lua-helper.exe`)**, **AviUtl2 (`aviutl2-helper.exe`)**, and **286 CC Effects (`ec-helper.exe`)** alongside `.aex` and system OpenFX plugins.

### 5. Built-in Local RPC, CLI & MCP Server for AI Agents
- Launching `pvvviutls.exe` automatically exposes an embedded localhost JSON-RPC server (`http://127.0.0.1:47821/rpc`), **JSON-RPC 2.0 MCP endpoint** (`http://127.0.0.1:47821/mcp`), live data ingestion (`/data/<nodeID>`), and **Web Control Surface** (`/control`), alongside standalone **`pvvviutls-cli.exe`** and **`pvvviutls-mcp.exe`**.

---

## Download & Installation

Grab the latest release from **[GitHub Releases](https://github.com/Batkixni/pvvviutls/releases)**:

| Platform | Architecture | Package |
| :--- | :--- | :--- |
| **Windows 11** | x64 (`windows/amd64`) | [`PVVVIUTLS-alpha0.2-windows-amd64.zip`](https://github.com/Batkixni/pvvviutls/releases/tag/alpha0.2) |

1. Extract `PVVVIUTLS-alpha0.2-windows-amd64.zip`.
2. Ensure [`ffmpeg`](https://ffmpeg.org/) and `ffprobe` are available on your `PATH` (used for hardware/CPU video decoding & export).
3. Launch **`pvvviutls.exe`**.

> [!NOTE]
> **About Unsigned Open-Source Builds**
> PVVVIUTLS is 100% open source and contains **zero telemetry**. Because this is an independent alpha build without a commercial Authenticode code-signing certificate, Windows SmartScreen may prompt on first launch. You are always welcome to inspect the source and compile it yourself with `CGO_ENABLED=0`.

---

## Keyboard Shortcuts

| Shortcut | Action |
| :--- | :--- |
| `Space` / `J` `K` `L` | Play / Pause & Shuttle |
| `Left` / `Right` (`Shift` ±10f) | Step Frame |
| `C` | Cut selected clip at playhead |
| `Q` / `W` | Ripple Cut Left (In → Playhead) / Ripple Cut Right (Playhead → Out) |
| `Shift+Delete` / `Shift+Backspace` | Ripple Delete selected clip(s) and close gap |
| `Alt+S` (hold `Alt` while dragging) | Toggle Magnetic Snap / Temporarily bypass snap |
| `Ctrl+C` / `Ctrl+V` / `Ctrl+D` | Copy / Paste / Duplicate selected layers or keyframes |
| `Ctrl+Shift+C` | Pre-compose selected layers |
| `Ctrl+A` / `Ctrl+K` | Quick Add Layer / Command Palette |
| `Ctrl+Z` / `Ctrl+Shift+Z` | Undo / Redo |
| `P` / `S` / `R` / `T` / `U` | Reveal Position / Scale / Rotation / Opacity / Animated |
| `F9` / `G` | Easy Ease keyframes / Toggle Curve Editor |
| `G` / `T` / `E` / `B` / `Esc` (Projector) | Grid / Test Card / Direct Corner Handles / Blackout / Close Output |
| `Wheel` / `Middle Drag` (Preview) | Zoom around cursor / Pan viewport |

---

## Build from Source

Requires **Go 1.24+** on Windows (pure Go, no C/C++ toolchain required):

```powershell
git clone https://github.com/Batkixni/pvvviutls.git
cd pvvviutls
$env:CGO_ENABLED = "0"
go test ./...
go build -ldflags="-H windowsgui" -o pvvviutls.exe ./cmd/avvvi
go build -o pvvviutls-cli.exe ./cmd/avvvi-cli
go build -o pvvviutls-mcp.exe ./cmd/avvvi-mcp
go build -o bin/web-helper.exe ./cmd/web-helper
go build -o bin/lua-helper.exe ./cmd/lua-helper
go build -o bin/aviutl2-helper.exe ./cmd/aviutl2-helper
```

---

## Documentation & License

- **Architecture & Roadmap**: [`AGENT.md`](AGENT.md)
- **Visual Language & Design System**: [`DESIGN.md`](DESIGN.md)
- **Out-of-Process Plugin Host**: [`Batkixni/fx-helpers`](https://github.com/Batkixni/fx-helpers) · [`tools/ec-helper/THIRD_PARTY_NOTICES.md`](tools/ec-helper/THIRD_PARTY_NOTICES.md)
- **License**: Licensed under the **[Mozilla Public License 2.0 (MPL-2.0)](LICENSE)**.
