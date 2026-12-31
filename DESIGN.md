# DESIGN.md — PVVVIUTLS Visual Language & Interaction System

## 1. Design Philosophy
PVVVIUTLS adopts **Windows 11 Fluent Design System** tailored for high-density motion graphics, compositing, and real-time operator graphs:
- **Direct-on-Mica Surfaces**: Panels sit directly on native Windows 11 DWM Mica / Mica Alt / Acrylic with crisp `1px` `ui.Divider()` hairlines — zero nested box-in-box clutter, zero hover-only floating overlays on the Preview viewport.
- **Overflow-Safe Title Bars**: Every window title bar strictly clips its left title/subtitle flex container (`s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)`) and pins right-hand actions (`s.Shrink(0)`) cleanly to the left of Windows 11's native `- □ ×` caption buttons.
- **Clean Typography & Copy**: Default **English (`en`)** with `Segoe UI Variable` for UI prose and tabular monospace (`Cascadia Mono` / `Consolas` with `tnum`) for timecodes, frame indices, and scrubbers. Zero third-party software names and zero decorative `()` parentheses in UI labels, menus, or window titles.
- **Tactile 60–120Hz Direct Manipulation**:
  - Local `dragVal` signals update numeric readouts and range fill bars at 120Hz with zero layout thrash.
  - Preview renders an isolated 60Hz interactive draft frame during drag without invalidating RAM Preview Cache, committing a full-resolution frame cleanly on release.
  - OS Explorer drag-and-drop works across all windows (`OnFileDrop`) alongside internal drag-to-apply from **Effects** onto any Timeline layer or Inspector.

---

## 2. Color & Elevation Tokens (`internal/ui/theme/tokens.go`)
| Token | Dark Value | Role |
| :--- | :--- | :--- |
| `ColorCanvas` | `#202020` | Primary Win11 Mica base surface |
| `ColorPanelElevated` | `#18181A` | Timeline track area, Node canvas, Bezier grid, stacked Effect/Mask cards |
| `ColorCanvasDeep` | `#111113` | Full-bleed Preview viewport backdrop |
| `ColorControl` | `#2C2C2E` | Resting WinUI 3 buttons, selects, NumberBoxes |
| `ColorControlHover` | `#36363A` | Hover state for controls & tabs |
| `ColorInputActive` | `#1A1D24` | Active scrub / text-edit / expression surface |
| `ColorAccent` | `#60CDFF` | Primary action, active Stopwatch, Playhead, selection gizmos |
| `ColorDanger` | `#F87171` | Active expression `fx` indicator, isolated worker fault badge |
| `ColorSocketRGBA` | `#60CDFF` | Unified `Image` socket & Mask accent (matches `ColorAccent`) |
| `ColorSocketVector` | `#8B9CF4` | Parametric `Vector` socket & pure Node Timeline bars |
| `ColorSocketFloat` | `#A1A1A6` | Live `Signal` float socket |

---

## 3. Studio Panel Taxonomy
| Panel | Window ID | Purpose |
| :--- | :--- | :--- |
| **Start** | `welcome` | Exclusive launch screen with **Open Project**, **Recent Projects**, and **New Project** setup; enters editor only after creating or opening a project |
| **Composition Settings** | `comp_settings` | Per-composition dialog opened from `+ Comp` or right-clicking any Comp in **Project** for Name, Preset, Resolution, FPS, Duration, Motion Blur, Shutter Angle, and Slow Shutter |
| **Timeline** | `timeline` | Central control menu bar, transport, Fast Shape + Pen toolbar, layer stack (drag-to-reorder, 3D toggle, inline scrubbing for Transform + stacked Effects + stacked Masks), Bezier Curve Editor, Time Navigator scrollbar, RAM Preview green bar |
| **Preview** | `preview`, `preview-<n>` | Solid docked title & bottom bars, Comp/Footage target selector, `+` button to spawn **unlimited independent Preview windows**, selection box, Anchor crosshair, 2.5D/3D RGB Orbital Gizmo, and priority interactive golden Mask Path / Box handle editing |
| **Inspector** | `inspector` | Semantic kind badge, compact `Blend | In | Dur`, `3D`/`MB` toggles, dedicated **3D Transform** section (`Position Z`, `Rotation X/Y/Z`) when `3D` is active, Transform + dedicated layer editors (with live-preview System Font picker), stackable **Effects** cards, and stackable **Masks** cards (`Rect`/`Ellipse`/`Path`, `Add`/`Subtract`/`Intersect`/`None`, Invert, Feather, Opacity, Expansion) |
| **Node Editor** | `patch` | Live signal operators with oscilloscopes, vector modifiers, image post-FX, inline keyframeable node params, Bezier noodles, crash-isolated worker controls |
| **Project** | `mediabin` | Multi-composition manager (`+ Comp`, right-click `Composition Settings`, `Open in New Preview`, `+ Nest`), collapsible Folders, imported Footage (images, real decoded MP4/MOV/MKV video, audio), `Pre-compose`, and `Collect` |
| **Effects** | `effects` | Searchable categorized tree of stackable Layer Effects, local `.aex`/`.ofx`/`.anm2` plugins, globally scanned OpenFX plugins, and Node Operators — click or drag directly onto any layer |
| **Curves & Align** | `flux` | Motion curve presets + interactive 4×4 Cubic Bezier pad + Copy/Paste/Flip, 3×3 Anchor Point quick-snap grid, 7-button Align bar, and Frame Nudge stepper |
| **Typography** | `character` | Dedicated Typography panel with searchable all-system-fonts live preview picker, Align, Fill/Stroke pickers, Size, Leading, Tracking, Stroke Width, Typewriter, and Wave |
| **Notes** | `notes-<n>` | Minimal multi-line project scratchpad (`Enter` for newlines, auto-saved inside `.pvv`) supporting **unlimited independent Notes windows** |
| **Playback** | `preview_ctrl` | Dedicated transport, Cache Before Playback, Range, Skip Frames, Proxy Resolution, Motion Blur, Shutter Angle, Slow Shutter, RAM Purge |
| **Export** | `export` | Dedicated Render Queue (`MP4 H.264`, `WebM VP9 Alpha`, `MOV ProRes 4444`, `Animated GIF`, `PNG Sequence`, CRF/Bitrate, Range, Motion Blur, live progress bar) |
| **Single-Window Workspace** | `docked` | Draggable vertical/horizontal splitters, swappable Left/Center/Right dock slots, saved user presets |

---

## 4. Full JavaScript Expression Reference
Attach expressions via the `fx` button or `Alt+Click` on any parameter Stopwatch, or via CLI/MCP (`param.expression` / `clip.effect_param`):
- **Full ES5/ES6 JavaScript**: `var`/`let`/`const`, `if`/`else`, `for`/`while`, functions, arrays, objects, `Math.*`.
- **Objects & Context**: `time`, `frame`, `fps`, `value`, `index`, `width`, `height`, `duration`, `inPoint`, `outPoint`, `numKeys`, `velocity`, `speed`, `thisComp` (`width`, `height`, `duration`, `frameDuration`, `fps`, `numLayers`, `layer`), `thisLayer` (`name`, `index`, `inPoint`, `outPoint`, `position`, `scale`, `rotation`, `opacity`, `anchorPoint`, `transform`, `effect`), `thisProperty`, and `effect(name)(param)`.
- **Built-in Functions**:
  - Vector Math: `add`, `sub`, `mul`, `div`, `clamp`, `dot`, `cross`, `length`, `normalize`, `lookAt`
  - Interpolation: `linear`, `ease`, `easeIn`, `easeOut`, `degreesToRadians`, `radiansToDegrees`
  - Temporal & Curves: `wiggle`, `temporalWiggle`, `smooth`, `loopOut`, `loopIn`, `loopOutDuration`, `loopInDuration`, `posterizeTime`, `key`, `nearestKey`, `valueAtTime`, `velocityAtTime`, `speedAtTime`
  - Noise & Color & Timecode: `seedRandom`, `random`, `gaussRandom`, `noise`, `rgbToHsl`, `hslToRgb`, `hexToRgb`, `timeToFrames`, `framesToTime`, `timeToTimecode`

---

## 5. Automation & Out-of-Process Contracts
- **Embedded HTTP RPC & MCP** (auto-started on launch):
  - `POST http://127.0.0.1:47821/rpc` — JSON RPC (`status`, `comp.*`, `comp.settings`, `layer.*`, `clip.*`, `clip.effect_add`, `clip.effect_param`, `clip.mask_add`, `preview.new`, `param.*`, `keyframe.*`, `curve.*`, `node.*`, `plugin.*`, `camera.optics`, `project.collect`, `workspace.preset`, `export.advanced`)
  - `POST http://127.0.0.1:47821/mcp` — Embedded JSON-RPC 2.0 MCP endpoint
  - `GET http://127.0.0.1:47821/health` — Live studio discovery
- **Out-of-Process `fx-helpers` (`protocol: 1`)**:
  - Spawned with `CREATE_NO_WINDOW` (hidden background process, zero console window).
  - Supports `ping`, `scan` (system OpenFX), `load`, `render` (Base64 RGBA8), `button`, `dialog`, `quit`.
