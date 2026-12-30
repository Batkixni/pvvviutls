<p align="center">
  <img src="docs/screenshots/cover.png" alt="PVVVIUTLS — Windows 11 原生動態圖像合成、時間軸與即時節點運算工作室" width="100%" />
</p>

<p align="center">
  <a href="README.md">English</a> &nbsp;·&nbsp;
  <a href="README.zh-TW.md"><strong>繁體中文</strong></a> &nbsp;·&nbsp;
  <a href="README.ja.md">日本語</a> &nbsp;·&nbsp;
  <a href="https://github.com/Batkixni/pvvviutls/releases">下載 Release</a> &nbsp;·&nbsp;
  <a href="DESIGN.md">設計規範</a>
</p>

<p align="center">
  <a href="https://github.com/Batkixni/pvvviutls/stargazers"><img src="https://shieldcn.dev/github/stars/Batkixni/pvvviutls.svg?variant=secondary" alt="GitHub Stars" /></a>
  <img src="https://shieldcn.dev/badge/Version-alpha0.1-60CDFF.svg" alt="alpha0.1" />
  <img src="https://shieldcn.dev/badge/Go-1.24+_Zero--CGO-00ADD8.svg" alt="Go 1.24+ Zero-CGO" />
  <img src="https://shieldcn.dev/badge/UI-MyGo_Fluent_2-60CDFF.svg" alt="MyGo Native UI" />
  <img src="https://shieldcn.dev/badge/Platform-Windows_11_x64-3F3F46.svg" alt="Windows 11 x64" />
</p>

<p align="center">
  <strong>開源、100% 原生的動態圖像合成、關鍵影格時間軸與即時節點運算工作室 — 以 Go + MyGo 打造。</strong><br/>
  無 Electron、零 CGO、零遙測。支援獨立行程隔離的真實 `.aex` 與 OpenFX 外掛生態。
</p>

---

## 介面預覽

| 關鍵影格時間軸與貝茲曲線編輯器 | 即時訊號與向量節點運算圖 |
| :---: | :---: |
| <img src="docs/screenshots/timeline.png" alt="關鍵影格時間軸與貝茲曲線編輯器" width="100%" /> | <img src="docs/screenshots/patch.png" alt="即時訊號與向量節點運算圖" width="100%" /> |

| 2.5D / 3D 空間操控環與光學相機 | 圖層疊加特效與向量遮罩 |
| :---: | :---: |
| <img src="docs/screenshots/preview3d.png" alt="2.5D / 3D 空間操控環與光學相機" width="100%" /> | <img src="docs/screenshots/masks.png" alt="圖層疊加特效與向量遮罩" width="100%" /> |

---

## 核心特色

### 1. 100% 原生高效能（無 Electron · Zero-CGO）
- 以純 **Go + [MyGo](https://github.com/egoist/mygo)**（`CGO_ENABLED=0`）編譯為原生 Windows 11 執行檔，採用 **Fluent 2 / WinUI 3** 介面與原生 DWM **Mica / Mica Alt / Acrylic** 材質。
- 內建零配置影格緩衝池（`FramePool`）、**RAM Preview 快取**與 Proxy 畫質切換（`Full` / `Half` / `Quarter`），拖曳操作採 60Hz 草稿預覽、放開後無縫切換原畫質。
- 預設**多視窗自由配置**，亦可隨時切換為可拖曳分隔條並儲存版面預設的**單視窗整合模式**。

### 2. 無限多開 Preview 視窗與畫布直接操控
- 支援**無限開啟多個獨立預覽視窗**，各自檢視不同的 Composition 或素材。
- 支援以滑鼠游標為中心的**滾輪縮放**與**中鍵拖拉平移**，選取外框精準貼齊真實素材比例。
- 畫布直接支援移動、縮放、旋轉、**2.5D / 3D RGB 軌道操控環**、鋼筆路徑點選、雙擊即時編輯文字，以及金色遮罩外框顯示。

### 3. 時間軸、曲線編輯器與 `Curves & Align`
- 支援圖層拖曳排序、偏好設定切換堆疊順序（上層在上／下層在上）、時間軸內直接拖曳數值、篩選與批次修改、`Ctrl+C`/`Ctrl+V`/`Ctrl+D`、按 `C` 立即切割、刪除圖層與自動清理空圖層。
- 內建貝茲曲線編輯器與獨立 **`Curves & Align`** 面板（曲線預設、4×4 貝茲拉桿、複製／貼上／反轉、3×3 中心點對齊、對齊列與影格微調）。
- 完整 **Project** 面板：資料夾整理、多合成切換（各合成獨立 `時 / 分 / 秒` Composition Settings）、**Pre-Compose**（`Ctrl+Shift+C`）與一鍵打包素材（**Collect**）。

### 4. 可疊加圖層特效、Adjustment Layer 與遮罩系統
- 可從 **Effects** 面板點擊或跨視窗直接拖曳套用多個內建特效（`Gaussian Blur`、`Bloom Glow`、`Color Grade`、`Kaleidoscope`、`Wave Displace`、`Pixelate`、`Chromatic Aberration`）與外掛至任意圖層，並同步顯示於 **Inspector** 與 **Timeline**。
- **Adjustment Layer** 會將下方所有已合成圖層交給其疊加的特效與遮罩處理，再合成回畫布。
- 支援多組可疊加 **Masks**（`Rect`、`Ellipse`、`Path`；`Add` / `Subtract` / `Intersect` / `None`、`Invert` 與全部可 Keyframe 的位置、大小、羽化、透明度、擴張）。

### 5. 崩潰隔離外部外掛宿主（`fx-helpers`）
- 透過 [Batkixni/fx-helpers](https://github.com/Batkixni/fx-helpers)（`aex-helper.exe` 與 `ofx-helper.exe`）於隱藏背景子行程（`CREATE_NO_WINDOW`）執行真實 `.aex` 與系統全域 **OpenFX（`.ofx.bundle`）** 外掛。
- 啟動自動掃描系統 OpenFX，所有外掛參數皆支援關鍵影格與表達式，且外掛異常時完全不影響主程式穩定性。

### 6. 完整 JavaScript 表達式引擎（`goja`）
- 內建純 Go ES5/ES6 JavaScript 引擎（`github.com/dop251/goja`），完整支援變數、條件、迴圈、函式、陣列與向量運算（`add`/`sub`/`mul`/`div`/`dot`/`cross`/`length`/`normalize`/`lookAt`/`clamp`）。
- 支援 `wiggle`、`temporalWiggle`、`smooth`、`loopOut`/`loopIn`、`linear`/`ease`/`easeIn`/`easeOut`、`posterizeTime`、`seedRandom`/`random`/`gaussRandom`/`noise`、`rgbToHsl`/`hslToRgb`/`hexToRgb`、`timeToTimecode`、`thisComp`、`thisLayer`、`thisProperty` 與 `effect(name)(param)`。

### 7. 真實影片解碼、檔案總管拖放與持續自動存檔
- 透過背景 `ffprobe` 與分段 LRU `ffmpeg` 管線即時解碼 `.mp4`/`.mov`/`.mkv`/`.webm`/`.avi`，並支援 Windows 檔案總管直接拖放匯入媒體、`.pvv` 專案與外掛。
- **持續原子自動存檔**：首次存檔（或開啟既有 `.pvv`）之後，每一步修改都會於背景自動原子寫入，不再需要反覆按 `Ctrl+S`。

### 8. 內建本機 RPC、CLI 與 AI Agent MCP 介面
- 開啟主程式即自動提供 `http://127.0.0.1:47821/rpc` 與內嵌 **MCP 端點**（`http://127.0.0.1:47821/mcp`），並隨附獨立 **`pvvviutls-cli.exe`** 與 **`pvvviutls-mcp.exe`**（超過 53 組操作工具）。

---

## 下載與安裝

前往 **[GitHub Releases](https://github.com/Batkixni/pvvviutls/releases)** 下載最新版本：

| 平台 | 架構 | 安裝包 |
| :--- | :--- | :--- |
| **Windows 11** | x64 (`windows/amd64`) | [`PVVVIUTLS-alpha0.1-windows-amd64.zip`](https://github.com/Batkixni/pvvviutls/releases/tag/alpha0.1) |

1. 解壓縮 `PVVVIUTLS-alpha0.1-windows-amd64.zip`。
2. 確認系統 `PATH` 已安裝 [`ffmpeg`](https://ffmpeg.org/) 與 `ffprobe`（影片解碼與匯出使用）。
3. 執行 **`pvvviutls.exe`** 即可開始使用。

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
```

---

## 技術文件

- **架構與自動化指南**：[`AGENT.md`](AGENT.md)
- **視覺與互動設計規範**：[`DESIGN.md`](DESIGN.md)
- **外掛宿主工具**：[`Batkixni/fx-helpers`](https://github.com/Batkixni/fx-helpers)
