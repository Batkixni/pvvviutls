<p align="center">
  <img src="docs/screenshots/cover.png" alt="PVVVIUTLS — Native Windows 11 motion graphics compositor, timeline & live operator graph" width="100%" />
</p>

<p align="center">
  <a href="README.md"><strong>English</strong></a> &nbsp;·&nbsp;
  <a href="README.zh-TW.md">繁體中文</a> &nbsp;·&nbsp;
  <a href="README.ja.md">日本語</a> &nbsp;·&nbsp;
  <a href="https://github.com/Batkixni/pvvviutls/releases">Releases</a> &nbsp;·&nbsp;
  <a href="DESIGN.md">Design System</a>
</p>

<p align="center">
  <a href="https://github.com/Batkixni/pvvviutls/stargazers"><img src="https://shieldcn.dev/github/stars/Batkixni/pvvviutls.svg?variant=secondary" alt="GitHub Stars" /></a>
  <img src="https://shieldcn.dev/badge/Version-alpha0.1-60CDFF.svg" alt="alpha0.1" />
  <img src="https://shieldcn.dev/badge/Go-1.24+_Zero--CGO-00ADD8.svg" alt="Go 1.24+ Zero-CGO" />
  <img src="https://shieldcn.dev/badge/UI-MyGo_Fluent_2-60CDFF.svg" alt="MyGo Native UI" />
  <img src="https://shieldcn.dev/badge/Platform-Windows_11_x64-3F3F46.svg" alt="Windows 11 x64" />
</p>

<p align="center">
  <strong>Open-source, 100% native motion graphics compositor, keyframe timeline, and live operator-graph studio — built with Go + MyGo.</strong><br/>
  Zero Electron. Zero CGO. Zero telemetry. Extensible out-of-process with real `.aex` & OpenFX plugins.
</p>

---

## Workspace Previews

| Keyframe Timeline & Bezier Curve Editor | Live Signal & Vector Operator Graph |
| :---: | :---: |
| <img src="docs/screenshots/timeline.png" alt="Keyframe Timeline & Bezier Curve Editor" width="100%" /> | <img src="docs/screenshots/patch.png" alt="Live Signal & Vector Operator Graph" width="100%" /> |

| 2.5D / 3D Spatial Gizmo & Optical Camera | Stackable Layer Effects & Vector Masks |
| :---: | :---: |
| <img src="docs/screenshots/preview3d.png" alt="2.5D / 3D Spatial Gizmo & Optical Camera" width="100%" /> | <img src="docs/screenshots/masks.png" alt="Stackable Layer Effects & Vector Masks" width="100%" /> |

---

## Core Highlights

### 1. 100% Native Performance (Zero Electron · Zero CGO)
- Compiled into a **Zero-CGO native Windows 11 binary** in **Go + [MyGo](https://github.com/egoist/mygo)** (`CGO_ENABLED=0`) rendered directly with Windows 11 **Fluent 2 / WinUI 3** and native DWM **Mica / Mica Alt / Acrylic** translucency.
- Instant cold start, pooled allocation-free frame rendering (`FramePool`), bounded **RAM Preview Cache** with Proxy resolution scaling (`Full` / `Half` / `Quarter`), and 60Hz interactive draft previews during scrubbing and gizmo dragging.
- Default **Multi-Window** floating layout + optional **Customizable Single-Window** docked workspace with draggable splitters and saved layout presets.

### 2. Unlimited Multi-Preview & Direct Canvas Manipulation
- Open **unlimited independent Preview windows** simultaneously — each viewing any Composition or imported Footage asset on its own.
- Smooth cursor-anchored **mouse-wheel zoom**, **middle-mouse drag panning**, and pixel-accurate selection boxes matching real footage dimensions.
- Direct on-canvas **Move**, **Scale**, **Rotate**, **2.5D / 3D RGB Orbital Gizmo**, **Pen Path** vertex drawing, double-click inline **Text** editing, and live golden **Mask** outlines.

### 3. Motion Graphics Timeline, Curve Editor & `Curves & Align`
- Layer stack with drag-to-reorder, configurable **Layer Stacking Order** (Top-on-Top or Bottom-on-Top), inline parameter scrubbing, live search/filter, batch edit, `Ctrl+C`/`Ctrl+V`/`Ctrl+D`, instant `C` cut at playhead, and automatic empty-layer cleanup.
- Interactive **Bezier Curve Editor** right inside the Timeline, paired with the dedicated **`Curves & Align`** panel (curve presets, 4×4 Cubic Bezier pad, Copy/Paste/Flip, 3×3 Anchor Point snap grid, 7-way Align strip, and Frame Nudge).
- Full **Project** panel with Folders, multi-composition management (`H:M:S` per-comp Composition Settings), **Pre-Compose** (`Ctrl+Shift+C`), and **Collect Project Files** portable packaging.

### 4. Stackable Layer Effects, Adjustment Layers & Masks
- Stack unlimited built-in effects (**Gaussian Blur**, **Bloom Glow**, **Color Grade**, **Kaleidoscope**, **Wave Displace**, **Pixelate**, **Chromatic Aberration**) and external `.aex` / `.ofx` plugins directly onto any layer by clicking or dragging from **Effects** onto Timeline, Inspector, or Preview.
- **Adjustment Layers** capture the accumulated composite of every layer beneath them, execute all stacked effects and masks, and blend back cleanly.
- Stackable **Layer Masks** (`Rect`, `Ellipse`, `Path`) with `Add` / `Subtract` / `Intersect` / `None`, `Invert`, and keyframeable `Position`, `Size`, `Feather`, `Opacity`, and `Expansion`.

### 5. Out-of-Process Crash-Isolated Plugins (`fx-helpers`)
- Powered by [Batkixni/fx-helpers](https://github.com/Batkixni/fx-helpers) (`aex-helper.exe` & `ofx-helper.exe`), running native third-party `.aex` and globally installed system **OpenFX (`.ofx.bundle`)** plugins in isolated hidden background processes (`CREATE_NO_WINDOW`).
- Automatically discovers system OpenFX plugins on launch, maps every parameter into keyframeable & expression-driven controls in both **Inspector** and **Timeline**, and isolates native plugin faults without crashing the studio.

### 6. Full JavaScript Motion Expression Engine (`goja`)
- Embedded pure-Go ES5/ES6 JavaScript engine (`github.com/dop251/goja`) supporting `var`/`let`/`const`, conditionals, loops, functions, arrays, and vector math (`add`, `sub`, `mul`, `div`, `dot`, `cross`, `length`, `normalize`, `lookAt`, `clamp`).
- Complete motion builtins: `wiggle`, `temporalWiggle`, `smooth`, `loopOut`/`loopIn`, `linear`/`ease`/`easeIn`/`easeOut`, `posterizeTime`, `seedRandom`/`random`/`gaussRandom`/`noise`, `rgbToHsl`/`hslToRgb`/`hexToRgb`, `timeToFrames`/`framesToTime`/`timeToTimecode`, `thisComp`, `thisLayer`, `thisProperty`, and `effect(name)(param)`.

### 7. Real Video Decoding, Explorer Drag-and-Drop & Continuous Auto-Save
- Zero-CGO `ffprobe` metadata probing + chunked LRU `ffmpeg` RGBA decoding for `.mp4`, `.mov`, `.mkv`, `.webm`, and `.avi`, plus native PNG/JPEG image compositing and deterministic multi-codec FFmpeg export (`MP4 H.264`, `WebM VP9 Alpha`, `MOV ProRes 4444`, `GIF`, `PNG Sequence`).
- Native Windows Explorer **drag-and-drop** onto any window for video, image, audio, `.pvv` projects, `.aex`/`.ofx` plugins, and `.anm2`/`.lua` scripts.
- **Continuous Atomic Auto-Save**: after your first `.pvv` save (or opening a project), every edit is automatically persisted atomically in the background.

### 8. Built-in Local RPC, CLI & MCP Server for AI Agents
- Launching `pvvviutls.exe` automatically exposes an embedded localhost JSON-RPC server (`http://127.0.0.1:47821/rpc`) and **JSON-RPC 2.0 MCP endpoint** (`http://127.0.0.1:47821/mcp`), alongside standalone **`pvvviutls-cli.exe`** and **`pvvviutls-mcp.exe`** (53+ tools covering comps, layers, effects, masks, keyframes, curves, expressions, node graph, preview windows, and export).

---

## Download & Installation

Grab the latest release from **[GitHub Releases](https://github.com/Batkixni/pvvviutls/releases)**:

| Platform | Architecture | Package |
| :--- | :--- | :--- |
| **Windows 11** | x64 (`windows/amd64`) | [`PVVVIUTLS-alpha0.1-windows-amd64.zip`](https://github.com/Batkixni/pvvviutls/releases/tag/alpha0.1) |

1. Extract `PVVVIUTLS-alpha0.1-windows-amd64.zip`.
2. Ensure [`ffmpeg`](https://ffmpeg.org/) and `ffprobe` are available on your `PATH` (used for video decoding & export).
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
| `Ctrl+C` / `Ctrl+V` | Copy / Paste selected layers or keyframes |
| `Ctrl+D` | Duplicate selected layer (with effects & masks) |
| `Ctrl+Shift+C` | Pre-compose selected layers |
| `Ctrl+A` / `Ctrl+K` | Quick Add Layer / Command Palette |
| `Ctrl+Z` / `Ctrl+Shift+Z` | Undo / Redo |
| `Delete` | Delete selected keyframes, clip, or layer |
| `P` / `S` / `R` / `T` / `U` | Reveal Position / Scale / Rotation / Opacity / Animated |
| `F9` / `G` | Easy Ease keyframes / Toggle Curve Editor |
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
```

---

## Documentation

- **Architecture & Agent Guide**: [`AGENT.md`](AGENT.md)
- **Visual Language & Design System**: [`DESIGN.md`](DESIGN.md)
- **Out-of-Process Plugin Host**: [`Batkixni/fx-helpers`](https://github.com/Batkixni/fx-helpers) · [`bin/README.md`](bin/README.md) · [`plugins/README.md`](plugins/README.md)
