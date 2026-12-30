# PVVVIUTLS

A lightweight, **Zero-CGO (`CGO_ENABLED=0`)** native Windows 11 motion graphics compositor, keyframe timeline, and live operator-graph studio built with pure Go and **MyGo** (WinUI 3 / Fluent 2 with native DWM Mica).

## Highlights

- **Native Windows 11 Fluent 2 UI** — Multi-window floating layout by default, plus a customizable Single-Window docked workspace with draggable splitters and saved layout presets.
- **Unlimited Multi-Preview Windows** — Open as many independent Preview windows as needed to inspect different Compositions or Footage simultaneously, with mouse-wheel zoom, middle-mouse pan, direct Move / Scale / Rotate / 3D Orbital gizmos, and golden Mask outlines.
- **Motion Graphics Timeline & Graph Editor** — Inline 120Hz scrubbing, Bezier Curve Editor, `Curves & Align` (curve presets, 3×3 anchor snap grid, align & nudge), drag-to-reorder layers, layer deletion & auto-cleanup, `Ctrl+C`/`Ctrl+V`/`Ctrl+D`, instant `C` cut at playhead, Pre-Compose, and `H:M:S` per-composition settings.
- **Stackable Effects & Masks** — Drag or click built-in effects (`Gaussian Blur`, `Bloom Glow`, `Color Grade`, `Kaleidoscope`, `Wave Displace`, `Pixelate`, `Chromatic Aberration`) and external plugins directly onto any layer or **Adjustment Layer** (affecting all layers beneath it), plus stackable `Rect` / `Ellipse` / `Path` Masks (`Add`, `Subtract`, `Intersect`, `Invert`, `Feather`, `Expansion`, `Opacity`).
- **Out-of-Process Crash-Isolated Plugins (`fx-helpers`)** — Runs `.aex` (`aex-helper.exe`) and globally installed system OpenFX `.ofx.bundle` (`ofx-helper.exe`) plugins out-of-process with zero console popups (`CREATE_NO_WINDOW`) and full keyframeable parameter control in both Inspector and Timeline.
- **Full JavaScript Motion Expression Engine (`goja`)** — Supports full ES5/ES6 JS (`var`/`let`/`const`, `if`/`else`, loops, functions, arrays/vectors, `Math.*`) plus `wiggle`, `temporalWiggle`, `smooth`, `loopOut`/`loopIn`, `linear`/`ease`/`easeIn`/`easeOut`, `posterizeTime`, `seedRandom`/`random`/`gaussRandom`/`noise`, `rgbToHsl`/`hslToRgb`/`hexToRgb`, `timeToTimecode`, `thisComp`, `thisLayer`, `thisProperty`, and `effect(name)(param)`.
- **Real Video Import & Explorer Drag-and-Drop** — Zero-CGO `ffprobe` + chunked LRU `ffmpeg` RGBA decoding for `.mp4`, `.mov`, `.mkv`, `.webm`, `.avi`, plus native OS file drag-and-drop across all windows.
- **Continuous Atomic Auto-Save** — After your first `.pvv` save (or when opening a project), every edit is automatically saved atomically in the background.
- **Built-in CLI & MCP Automation** — Automatically exposes `http://127.0.0.1:47821/rpc` and `http://127.0.0.1:47821/mcp`, plus standalone `pvvviutls-cli.exe` and `pvvviutls-mcp.exe`.

## Quick Start (Windows 11)

1. Download **`PVVVIUTLS-alpha0.1-windows-amd64.zip`** from the [Releases](../../releases) page and extract it.
2. Ensure [`ffmpeg`](https://ffmpeg.org/) and `ffprobe` are on your `PATH` (used for video decoding & export).
3. Launch **`pvvviutls.exe`**.
4. Optional: drop `.aex` / `.ofx` plugins into `plugins/` or `.anm2` / `.lua` scripts into `scripts/` (system-wide OpenFX bundles in `C:\Program Files\Common Files\OFX\Plugins` are discovered automatically).

## Keyboard Shortcuts

| Shortcut | Action |
| :--- | :--- |
| `Space` / `J` `K` `L` | Play / Pause & Shuttle |
| `Left` / `Right` (`Shift` ±10f) | Step Frame |
| `C` | Cut selected clip at playhead |
| `Ctrl+C` / `Ctrl+V` | Copy / Paste selected layers or keyframes |
| `Ctrl+D` | Duplicate selected layer |
| `Ctrl+Shift+C` | Pre-compose selected layers |
| `Ctrl+A` / `Ctrl+K` | Quick Add Layer / Command Palette |
| `Ctrl+Z` / `Ctrl+Shift+Z` | Undo / Redo |
| `Delete` | Delete selected keyframes, clip, or layer |
| `P` / `S` / `R` / `T` / `U` | Reveal Position / Scale / Rotation / Opacity / Animated properties |
| `F9` / `G` | Easy Ease selected keyframes / Toggle Curve Editor |
| `Wheel` / `Middle Drag` (Preview) | Zoom around cursor / Pan viewport |

## Building from Source

Requires Go 1.24+ on Windows (pure Go, no C compiler needed):

```powershell
$env:CGO_ENABLED = "0"
go test ./...
go build -ldflags="-H windowsgui" -o pvvviutls.exe ./cmd/avvvi
go build -o pvvviutls-cli.exe ./cmd/avvvi-cli
go build -o pvvviutls-mcp.exe ./cmd/avvvi-mcp
```

See [AGENT.md](AGENT.md) and [DESIGN.md](DESIGN.md) for architecture details, MCP/RPC contracts, and UI guidelines.
