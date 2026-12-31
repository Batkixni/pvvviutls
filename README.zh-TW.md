<p align="center">
  <img src="docs/icon.png" alt="PVVVIUTLS" width="160" height="160" />
</p>

<h1 align="center">PVVVIUTLS</h1>

<p align="center">
  <a href="README.md">English</a> &nbsp;·&nbsp;
  <a href="README.zh-TW.md"><strong>繁體中文</strong></a> &nbsp;·&nbsp;
  <a href="README.ja.md">日本語</a> &nbsp;·&nbsp;
  <a href="https://github.com/Batkixni/pvvviutls/releases">下載 Release</a> &nbsp;·&nbsp;
  <a href="DESIGN.md">設計規範</a>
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
  <strong>開源、Zero-CGO 原生 Windows 11 統一創作工作站：整合動態設計、即時節點合成、廣播圖層與互動投影 Mapping — 以 Go + MyGo 打造。</strong><br/>
  無 Electron、零 CGO、零遙測。所有外部外掛、286 個 CC 特效、Web Source、Lua 與 AviUtl2 皆採獨立子行程崩潰隔離。
</p>

<p align="center">
  <img src="docs/preview.png" alt="PVVVIUTLS 主介面截圖" width="100%" />
</p>

---

## `alpha0.2` 重點更新

- **Studio / Live 雙模式架構與獨立 Mode Bar**：透過獨立浮動 **Mode Bar** 一鍵切換離線合成（`Studio` Pull 模式，保留完整時間軸）與 60Hz 即時演出（`Live` Push 模式），各自記憶視窗位置，內建 `MasterClock`、Tap Tempo 與 `ms / 16.6ms` 幀預算監控 HUD。
- **統一 Live Graph（`Image` / `Signal`）與 Comp 參數外露**：在 Studio Inspector 任意屬性旁一鍵 **`Expose to Live`**；可將同一 Comp 多次實例化進 **Live Graph** 並各自覆寫參數（`Overrides`），外露 `media` 自動長出 `Image Input` 接點；內建 Ping-Pong **`Feedback`**、**`HLSL / ISF Shader`**（`shaders/` 存檔 <100ms 熱重載）、**`Spout2`** 透明輸出入、**`Audio FFT`**、**`LFO`**、**`OSC / MIDI`**、**`Data Feed`**、`goja` `chop()` 橋接與 `.pvv-rig` 黑盒打包。
- **Arena / TD 風格互動式投影 Mapping 與全螢幕輸出**：內建獨立 **`Projection Mapping`** 視窗，提供 **`Input Selection`** 裁切框與 **`Output Transform`** 四點透視 Homography 拖曳、多 Slice 與四邊 Soft-Edge Gamma 邊緣融合、校準格線與測試圖卡；支援 **Per-Monitor DPI Aware** 無邊框外接投影螢幕輸出，並可直接在投影牆面上拖拉 4 角點對齊。
- **內建 286 個開源 CC 特效（`ec-helper.exe`）**：整合純 Rust EffectCraft 特效庫（MIT / Apache-2.0），獨立子行程隔離執行，開箱即套用並支援 Keyframe。
- **Web Source（`pvv-web.json`）、PSD/PSB 熱重載與 SVG 向量匯入**：拖入 HTML/CSS/Canvas/Three.js 資料夾即可作為透明圖層並支援離線逐幀確定性算圖（`window.pvv`）；`.psd` 支援群組、混合模式、剪裁遮色片與外部存檔熱重載（保留 Keyframe）。
- **廣播級 Cue 狀態機、OBS WebSocket 與手機 Web 遙控台**：內建 `In / Loop / Out` 與 Stinger CutPoint、OBS WebSocket v5 連線，以及自動依外露參數生成的手機／平板遙控頁（`http://<IP>:47821/control`）。
- **時間軸剪輯體驗與記憶體／硬解效能升級**：新增 **Ripple Cut（`Q` / `W`）**、**Ripple Delete（`Shift+Del`）**、**Ripple 編輯模式**、**磁力自動對齊（`Snap` / `Alt+S`）** 與青色吸附對齊線、素材起訖邊緣 `↔` 縮放游標提示；加入 **GPU 硬體影片解碼／H.264 編碼**、停止播放自動釋放 RAM 與一鍵 **`RAM · Free`** 按鈕。

---

## 核心特色

### 1. 100% 原生高效能（無 Electron · Zero-CGO · 硬體加速）
- 以純 **Go + [MyGo](https://github.com/egoist/mygo)**（`CGO_ENABLED=0`）編譯為原生 Windows 11 執行檔，採用 **Fluent 2 / WinUI 3** 統一設計規範與原生 DWM **Mica / Mica Alt / Acrylic** 材質。
- 零配置影格緩衝池（`FramePool`）、滑動視窗 **RAM Preview 快取**、停止播放自動回收記憶體與一鍵 **`RAM · Free`**，搭配 **GPU 硬解**（`d3d11va`/`dxva2`/`cuda`/`qsv`）與 **GPU 硬編**（`h264_nvenc`/`h264_amf`/`h264_qsv`）。
- 所有子行程（`ffmpeg`、`aex-helper`、`ofx-helper`、`ec-helper`、`web-helper`、`lua-helper`、`aviutl2-helper`）全面綁定 Windows **Job Object**，關閉主程式零殘留孤兒行程。

### 2. Live Graph 即時節點網路與 Comp 外露模板
- 拖曳節點即時 120Hz 更新，平滑貝茲接線，統一 `#60CDFF` 視覺語彙；支援 `Comp`、`Composite`、`Transform`、`Feedback`、`Projection Warp`、`HLSL / ISF Shader`、`Spout Output/Input`、`LFO`、`Audio FFT`、`OSC / MIDI` 與 `Data Feed`。
- Studio 單一圖層可掛載局部 **`Sub-Patch`** 節點特效，兼顧圖層直覺與節點彈性；`goja` 表達式可直接透過 `chop("PulseLFO", "out")` 讀取即時訊號。

### 3. 互動投影 Mapping、Spout2 與現場製播
- Mode Bar 點選 **`Mapping`** 即可多 Slice 切分畫面、拖拉 4 角點 Homography、設定四邊羽化 Gamma，並透過 **`Output`** 推送至任意實體外接螢幕（支援 `G` 格線、`T` 測試卡、`E` 螢幕角點、`B` 黑屏、`Esc` 關閉）。
- 內建純 Go **Spout2 共享記憶體透明通道**、**OBS WebSocket v5** 與手機瀏覽器即時遙控面版（`http://<IP>:47821/control`）。

### 4. 時間軸剪輯、設計稿生態與外掛隔離
- 支援 **Ripple Cut（`Q`/`W`）**、**Ripple Delete（`Shift+Del`）**、**磁力吸附（`Snap`）**、邊緣縮放游標、`Midpoints` 中間點、貝茲曲線編輯器與 `Curves & Align`。
- 完整支援 **PSD/PSB 匯入與熱重載**、**SVG 路徑匯入**、**286 個 CC 特效（`ec-helper`）**、**`.aex` / OpenFX 外掛**、**Lua 腳本（`lua-helper`）** 與 **AviUtl2 外掛宿主（`aviutl2-helper`）**。

---

## 下載與安裝

前往 **[GitHub Releases](https://github.com/Batkixni/pvvviutls/releases)** 下載最新版本：

| 平台 | 架構 | 安裝包 |
| :--- | :--- | :--- |
| **Windows 11** | x64 (`windows/amd64`) | [`PVVVIUTLS-alpha0.2-windows-amd64.zip`](https://github.com/Batkixni/pvvviutls/releases/tag/alpha0.2) |

1. 解壓縮 `PVVVIUTLS-alpha0.2-windows-amd64.zip`。
2. 確認系統 `PATH` 已安裝 [`ffmpeg`](https://ffmpeg.org/) 與 `ffprobe`（影片硬解／軟解與匯出使用）。
3. 執行 **`pvvviutls.exe`** 即可開始使用。

---

## 常用快速鍵

| 快速鍵 | 功能 |
| :--- | :--- |
| `Space` / `J` `K` `L` | 播放／暫停與快進倒轉 |
| `Left` / `Right`（`Shift` ±10f） | 逐格移動 |
| `C` | 在播放頭位置切割素材 |
| `Q` / `W` | Ripple Cut Left（切左並補縫）／Ripple Cut Right（切右並補縫） |
| `Shift+Delete` / `Shift+Backspace` | Ripple Delete（波紋刪除並自動補縫） |
| `Alt+S`（拖曳時按住 `Alt`） | 切換磁力自動對齊／暫時關閉磁力吸附 |
| `Ctrl+C` / `Ctrl+V` / `Ctrl+D` | 複製／貼上／重製圖層或關鍵影格 |
| `Ctrl+Shift+C` | Pre-compose 群組為預合成 |
| `Ctrl+A` / `Ctrl+K` | 快速新增圖層／指令面板 |
| `Ctrl+Z` / `Ctrl+Shift+Z` | 復原／重做 |
| `G` / `T` / `E` / `B` / `Esc`（投影輸出） | 校準格線／測試卡／螢幕直接拖角點／黑屏／關閉投影 |

---

## 自行編譯

僅需 Windows 與 **Go 1.24+**（純 Go 零 CGO，無需 C/C++ 編譯器）：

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

## 技術文件與授權條款

- **架構與路線圖**：[`AGENT.md`](AGENT.md)
- **視覺與互動設計規範**：[`DESIGN.md`](DESIGN.md)
- **外掛與第三方授權**：[`Batkixni/fx-helpers`](https://github.com/Batkixni/fx-helpers) · [`tools/ec-helper/THIRD_PARTY_NOTICES.md`](tools/ec-helper/THIRD_PARTY_NOTICES.md)
- **授權條款**：本專案採用 **[Mozilla Public License 2.0 (MPL-2.0)](LICENSE)** 開源授權。
