# AGENT.md — PVVVIUTLS Architecture, Engineering Guide & Roadmap

## 1. Project Overview
**PVVVIUTLS** (`.pvv` project format) is a lightweight, Zero-CGO (`CGO_ENABLED=0`) native Windows 11 desktop studio combining:
- **Opening Panel Launch Flow**: Starts cleanly at the **Start** screen (`WinWelcome`) with **New Project**, **Open Project**, and **Recent Projects** (`%APPDATA%\pvvviutls\recent_projects.json`), with zero pre-populated demo scenes; editor windows open only after creating or opening a project.
- **Per-Composition Settings**: Clicking `+ Comp` or right-clicking any Composition in **Project** opens **Composition Settings** (`WinCompSettings`) for that specific composition's Name, Preset, Width, Height, FPS, Duration, Motion Blur, Shutter Angle, and Slow Shutter.
- **Multi-Window, Customizable Single-Window & Unlimited Multi-Preview**:
  - Default multi-window layout + customizable Single-Window workspace (draggable splitters, swappable dock panels, saved layout presets in `%APPDATA%\pvvviutls\workspace_presets.json`).
  - **Unlimited Dynamic Multi-Preview** (`WindowManager.OpenNewPreviewWindow`): spawn as many independent Preview windows (`Preview 2`, `Preview 3`, ...) as needed, each viewing any Composition or Footage asset independently.
- **Real Video Decoding + OS Drag-and-Drop**:
  - Zero-CGO `ffprobe` metadata probing + bounded-memory LRU chunked `ffmpeg` RGBA video decoder (`internal/engine/video_decode.go`) with `CREATE_NO_WINDOW` hidden console execution.
  - Native Windows Explorer drag-and-drop (`w.OnFileDrop`) across all windows for `.mp4`, `.mov`, `.mkv`, `.webm`, `.png`, `.jpg`, `.wav`, `.mp3`, `.pvv`, `.aex`, `.ofx`, and `.anm2`.
- **Stackable Layer Effects & Layer Masks**:
  - Multiple built-in effects (`Gaussian Blur`, `Bloom Glow`, `Color Grade`, `Kaleidoscope`, `Wave Displace`, `Pixelate`, `Chromatic Aberration`) and out-of-process `.aex`/`.ofx` plugins stack directly on any layer (`Clip.Effects`), configurable in both **Inspector** and **Timeline** (including drag-to-apply from **Effects**).
  - Stackable **Layer Masks** (`Clip.Masks`) supporting `Rectangle`, `Ellipse`, and `Path` polygons, `Add`/`Subtract`/`Intersect`/`None` modes, `Invert`, and keyframeable/expression-driven `Position`, `Size`, `Feather`, `Opacity`, and `Expansion`, rendered with golden interactive outlines in **Preview**.
- **Full JavaScript Motion Expression Engine (`github.com/dop251/goja`)** (`internal/engine/expression.go`):
  - Full ES5/ES6 JavaScript (`var`/`let`/`const`, `if`/`else`, loops, functions, arrays/vectors, `Math.*`) + complete motion builtins: `add`/`sub`/`mul`/`div`/`dot`/`cross`/`length`/`normalize`/`lookAt`/`clamp`, `linear`/`ease`/`easeIn`/`easeOut`, `wiggle`/`temporalWiggle`/`smooth`, `loopOut`/`loopIn`/`loopOutDuration`/`loopInDuration`, `posterizeTime`, `seedRandom`/`random`/`gaussRandom`/`noise`, `rgbToHsl`/`hslToRgb`/`hexToRgb`, `timeToFrames`/`framesToTime`/`timeToTimecode`, `thisComp`, `thisLayer`, `thisProperty`, and `effect(name)(param)`.
- **Out-of-Process Crash-Isolated Plugins (`fx-helpers`)**: Real live loading, parameter discovery, keyframing, and per-frame RGBA8 rendering of `.aex` (`bin/aex-helper.exe`) and globally installed system `.ofx` (`bin/ofx-helper.exe` auto-scanned on launch) with `CREATE_NO_WINDOW` background execution.
- **Full AI Agent Automation (Built-in RPC + Embedded `/mcp` + CLI + Stdio MCP)**: Launching `pvvviutls.exe` automatically exposes `http://127.0.0.1:47821/rpc` and `http://127.0.0.1:47821/mcp` alongside `pvvviutls-cli.exe` and `pvvviutls-mcp.exe` (53+ RPC/MCP tools including `clip.effect_add`, `clip.effect_param`, `clip.mask_add`, `comp.settings`, `preview.new`).

---

## 2. Hard Engineering Constraints
- **Zero-CGO**: Every build MUST compile with `CGO_ENABLED=0` (`go build -ldflags="-H windowsgui" -o pvvviutls.exe ./cmd/avvvi`).
- **UI Framework**: Pure Go + **MyGo (`github.com/egoist/mygo v1.0.0-beta.19`)** GPU-rendered native WinUI 3 / Fluent 2 with Windows 11 DWM Mica / Mica Alt / Acrylic.
- **Critical MyGo Rules**:
  1. `ui.Watch` on `bool` fires on initial mount when the initial value is `true` — ALWAYS guard boolean watchers with `first := true; if first { first = false; return }`.
  2. `.PopoverMenuButton(fn)` opens on **left-click**; `.PopoverMenu(fn)` opens on **right-click**.
  3. `p.Line(...)` only paints axis-aligned lines — use `ui.Path` + `p.StrokePath(...)` for diagonal lines, curves, ellipses, and 3D orbital rings.
  4. Never call `mygo.Theme.SetSource(...)` before `mygo.App.WhenReady` (guard with `mygo.App.IsReady()`).
  5. Always clip left titlebar rows (`s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)`) and keep right buttons `s.Shrink(0)` so narrow windows never collide with Windows' native `- □ ×` caption area.
- **Clean UI Copy Rules**:
  - Default language is pure **English (`en`)**; `zh-TW` and `ja` are selectable in Settings.
  - Zero third-party software names and zero decorative `()` parentheses in visible UI labels, titles, menus, and dropdowns.
- **Zero Console Popups**: All child processes (`aex-helper.exe`, `ofx-helper.exe`, `ffmpeg.exe`, `ffprobe.exe`) MUST hide console windows via `CREATE_NO_WINDOW`.

---

## 3. Package Map
| Package | Responsibility |
| :--- | :--- |
| `cmd/avvvi` | Main GUI binary (`pvvviutls.exe`, `-H windowsgui`), starts with Opening Panel and embedded RPC + `/mcp` server |
| `cmd/avvvi-cli` | Standalone CLI client (`pvvviutls-cli.exe`) targeting `127.0.0.1:47821` |
| `cmd/avvvi-mcp` | Stdio MCP bridge (`pvvviutls-mcp.exe`) with automatic headless fallback |
| `internal/engine` | Deterministic evaluator, `FramePool`, RAM `FrameCache`, `video_decode.go`, Goja `expression.go`, `masks_effects.go`, `optics_3d.go`, `text_render.go`, `shape_render.go`, `node_ops.go`, multi-comp & `CollectProjectFiles` |
| `internal/ipc` | Out-of-process `Batkixni/fx-helpers` (`protocol: 1`) supervisor (`aex-helper`, `ofx-helper`), `CREATE_NO_WINDOW`, `FrameRingBuffer` |
| `internal/export` | Pull-model deterministic FFmpeg exporter (`h264`, `vp9`, `prores`, `gif`, `png_seq`) with bounded channel backpressure & hidden console |
| `internal/plugins` | Auto-discovery registry for `plugins/`, `scripts/`, and global system OpenFX scan |
| `internal/importer` | Pure-Go `.aep`/`.aepx` and `.exo`/`.object` importers |
| `internal/script` | `.anm2`/`.anm`/`.lua` header parser (`--track`, `--check`, `--color`) |
| `internal/i18n` | Pure single-language localization (`en` default, `zh-TW`, `ja`) |
| `internal/control` | Localhost JSON-RPC (`/rpc`), embedded MCP HTTP endpoint (`/mcp`), and health check (`/health`) |
| `internal/ui/theme` | WinUI 3 Fluent 2 design tokens (`tokens.go`) and 16×16 Fluent SVG icons (`icons.go`) |
| `internal/ui/components` | Live 120Hz `ScrubbableInput` (Stopwatch, `‹ ›` keyframe stepper, inline `fx` expression editor), `FluentColorPickerKeyable`, overflow-safe `FluentWindowTitleBar`, Command Palette |
| `internal/ui/windows` | All studio panels: `Timeline`, `Preview` (+ unlimited dynamic previews), `Patch`, `Inspector` (with stackable `Effects` & `Masks`), `Project`, `Effects`, `Curves & Align`, `Typo`, `Playback`, `Start`, `Composition Settings`, `Export`, `Settings`, and customizable `Docked` Single-Window workspace |

---

## 4. Build, Test & Packaging
```powershell
$env:CGO_ENABLED="0"
go vet ./...
go test -v ./...
go build -ldflags="-H windowsgui" -o pvvviutls.exe ./cmd/avvvi
go build -o pvvviutls-cli.exe ./cmd/avvvi-cli
go build -o pvvviutls-mcp.exe ./cmd/avvvi-mcp
```
All-in-one portable package lives in `dist/PVVVIUTLS/` (contains `pvvviutls.exe`, `pvvviutls-cli.exe`, `pvvviutls-mcp.exe`, `bin/aex-helper.exe`, `bin/ofx-helper.exe`, `plugins/`, `scripts/`).
