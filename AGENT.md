# AGENT.md — PVVVIUTLS Master Architecture, Roadmap & Verification Protocol

## 1. 專案定位與核心架構（Unified Canvas for New Media Creators）
**PVVVIUTLS**（唸作 *Pviutls* / *P-V-utils*）是一款 Zero-CGO、原生 Windows 11 的極致輕量創作工作站。

### 產品哲學：不當重工業砂石車，當跨界創作者的瑞士刀
* **不做什麼**：不跟 Nuke / Fusion / Houdini 拚好萊塢重工業管線，不跟 OBS 搶編碼推流，不硬拚 vMix 商業硬體多軌，也**絕不做 DaVinci Resolve 那種打斷心流的多分頁肥大結構**。
* **做什麼**：把**平面設計的審美（PSD/SVG）、動態設計的節奏（AviUtl/AE）、Creative Coding 的即時性（vvvv/TD/Web）、以及現場輸出（Arena 投影 / OBS 轉播中間層）**，收斂進同一個開起來不到一秒的統一畫布。

### 雙模式執行路徑（Blender 式 Workspace 切分）
同一套底層資產（Comp、Rig、Web Source、Shader、外掛），嚴格切分兩條互不干擾的執行與介面路徑：
1. **Studio 模式（MG / PV / 離線特效合成）**
   * **驅動**：Pull Model（由 Timeline Playhead 與離線算圖驅動）。
   * **策略**：品質與確定性優先，維持純粹的圖層思維（AE / AviUtl 手感），靠 RAM Preview Cache 預覽。
   * **圖層與節點邊界**：**嚴禁強制 1:1 雙向同步**（避免圖層多時節點圖變義大利麵條）。單一圖層若有複雜分支需求，僅透過掛載局部 **`Sub-Patch 特效`** 進入該圖層專屬小型節點圖。
   * **介面**：純淨呈現 `Preview` + `Timeline` + `Inspector` + `Curves`，**完全隱藏**導播與總控面板。
2. **Live 模式（TD / VJ / 投影 / OBS 轉播中間層）**
   * **驅動**：Push Model（由常駐 60Hz `LiveTicker` 與 Master Clock 驅動）。
   * **策略**：嚴格死守 16.6ms 幀預算，超時節點標黃警告，不拖垮主迴圈。
   * **介面**：喚出 `Patch（節點圖）`、`Cue / Show Control（總控）`、`Spout / OBS 狀態列`。

---

## 2. 不可妥協的硬性約束（Hard Constraints）
* **Zero-CGO 鐵律**：全專案必須維持 `CGO_ENABLED=0` 可編譯通過。任何需要 C/C++/Rust 的功能（`.aex`、`.ofx`、`.auf2`、`ec-helper`、WebView2、D3D11、Spout2），一律透過 **純 Go `syscall`/COM** 或 **獨立子行程（Out-of-Process Worker）** 實現。
* **統一參數介面（Unified `ParamSchema`）**：Comp 外露參數、`pvv-web.json`、HLSL/ISF Shader、`fx-helpers` / `ec-helper` 外掛，全系統共用同一套標準參數型別（`string`、`float`、`int`、`bool`、`color`、`select`、`media`、`trigger`），確保 Inspector、Keyframe、`goja`、Web 遙控台與 MCP 零額外適配成本。
* **絕對崩潰隔離（Crash Isolation）**：第三方外掛與網頁渲染器崩潰時，**嚴禁導致主程式閃退或彈出系統錯誤窗**。僅標紅對應節點並提供一鍵重啟。
* **熱路徑零配置（Zero-Allocation Render Loop）**：每幀求值與合成路徑禁止頻繁 `make` slice 或字串拼接，必須複用 `FramePool` / `sync.Pool`。
* **Zero Console Popups & Job Object Cleanup**：所有子行程（`ffmpeg`、`ffprobe`、`aex-helper`、`ofx-helper`、`ec-helper`、`web-helper`、`lua-helper`、`aviutl2-helper`）必須帶 `CREATE_NO_WINDOW` 並綁定 Windows Job Object（`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`）。
* **UI 反廉價規範（Anti-Slop Design System）**：
  * 保留 AviUtl 1.0 可拆式多視窗自由度；調色與輸出皆為輕量浮動面板，不設獨立分頁。
  * 所有色彩、4px 基準間距、圓角、字級必須引用 `DESIGN.md` 與 `internal/ui/theme/tokens.go`，**嚴禁 Magic Numbers**。
  * 所有時間碼、FPS、座標與數值強制使用 **Tabular Monospace（等寬數字）**。
  * 全面使用 **Scrubbable Input**（Drag 調值、`Shift` 微調、雙擊算式、`Alt+Click` 重置）取代傳統滑桿。
  * **Clean UI Copy Rules**：預設語言為純英文 (`en`)，支援 `zh-TW` / `ja`；可見 UI 標籤、標題、選單與下拉清單禁止出現第三方軟體名稱與裝飾性括號 `()`。
* **Critical MyGo Rules (`github.com/egoist/mygo v1.0.0-beta.19`)**：
  1. `ui.Watch` on `bool` fires on initial mount when initial value is `true` — ALWAYS guard boolean watchers with `first := true; if first { first = false; return }`.
  2. `.PopoverMenuButton(fn)` opens on **left-click**; `.PopoverMenu(fn)` opens on **right-click**.
  3. `p.Line(...)` only paints axis-aligned lines — use `ui.Path` + `p.StrokePath(...)` for diagonal lines, curves, ellipses, and 3D orbital rings.
  4. Never call `mygo.Theme.SetSource(...)` before `mygo.App.WhenReady` (guard with `mygo.App.IsReady()`).
  5. Always clip left titlebar rows (`s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)`) and keep right buttons `s.Shrink(0)` so narrow windows never collide with Windows' native `- □ ×` caption area.

---

## 3. Agent 開發與「防造假」自我檢查協議（Check-Back Protocol）
AI Coding Agent 在執行任何 Todo 項目時，**必須**遵守以下閉環，禁止留下空殼函式（Stub）、假數據或未接線的 UI：

1. **禁止宣告完成直到驗證通過**：每完成一個勾選項，必須依序執行：
   * `CGO_ENABLED=0 go build ./...`（確認編譯通過）
   * `CGO_ENABLED=0 go test ./...`（確認單元與整合測試全過、無 Regression）
   * 檢查檔案存在性與接線完整性（UI 按鈕是否真的觸發 Engine？RPC/MCP 是否同步暴露？）。
2. **反 Stub 檢查**：嚴禁寫出 `// TODO: implement`、`return nil` 或寫死回傳值就勾選完成。
3. **跨模組同步檢查**：凡是新增圖層類型、節點類型或屬性，必須同步檢查四個地方是否接通：
   * `(1) 資料結構與 .pvv 序列化/反序列化`
   * `(2) Engine 求值與渲染`
   * `(3) Inspector UI 顯示與互動`
   * `(4) Undo/Redo 與 Atomic Auto-Save`

---

## 4. Master Roadmap & Detailed Todo List

### Phase 0: 既有底座加固與開源特效庫快充（Baseline & Quick Wins）
> 確保現有 alpha 0.1 核心穩固，並善用開源 MIT 資源快速補齊基礎 CC 特效庫。

- [x] **0.1 專案序列化相容性測試**：建立 `.pvv` 專案檔的 Golden File 測試，確保往後新增 Node/Web/Live/PSD 欄位不會破壞舊檔讀取。
- [x] **0.2 `fx-helpers` 長駐 IPC 壓測**：驗證 `aex-helper.exe` / `ofx-helper.exe` 連續算圖 1,000 幀無 Memory Leak 與 Zombie Process。
- [x] **0.3 輸出管線背壓驗證**：確認 FFmpeg Pipe 輸出 4K/60fps 時，RAM 佔用維持平穩直線且能中途安全取消（Cancel 不留殘檔）。
- [x] **0.4 EffectCraft 特效庫封裝 (`ec-helper.exe`)**：抽出 EffectCraft（MIT / Apache-2.0 雙授權）純 Rust effects crate，比照 `fx-helpers` 協定包成獨立常駐 Worker，快速補齊 286 個基礎 CC 特效（保留原授權聲明，不含品牌素材）。

* **⚠️ 注意事項**：
  * Windows 所有子行程（`ffmpeg`、`aex-helper`、`ofx-helper`、`ec-helper`）必須綁定 **Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`)**，防止主程式異常關閉時留下孤兒行程。
* **🧪 必備測試**：
  * `go test ./internal/export/... -run TestExportCancelAndCleanup`
  * 模擬強殺 `aex-helper.exe` / `ec-helper.exe` PID，驗證主程式不閃退且自動將節點標紅。
* **✅ 驗收 Check**：
  * [ ] 關閉主程式後，Windows 工作管理員中零殘留子行程。
  * [ ] 連續輸出 30 秒 1080p 影片，RAM 波動小於 150MB。
  * [ ] 可在 Studio 圖層直接套用來自 `ec-helper` 的 CC 特效並正常打 Keyframe。

---

### Phase 1: 雙模式架構、統一 `ParamSchema` 與時鐘分離
> 把「時間軸」從引擎心臟降級為「其中一個訊號源」，並建立全系統統一的參數規格。

- [x] **1.1 定義全系統統一 `ParamSchema` (`internal/param`)**：實作標準型別（`string`、`float`、`int`、`bool`、`color`、`select`、`media`、`trigger`）與序列化規格。
- [x] **1.2 建立 `LiveTicker` 與 `MasterClock`**：在 `internal/engine` 實作獨立於 Timeline Playhead 的常駐 60Hz 迴圈，支援 BPM、Tap Tempo 與 Frame Budget 監控。
- [x] **1.3 Workspace 雙模式切換器**：在頂部極簡列實作 `Studio` / `Live` 模式切換，各自獨立記憶多視窗位置與顯示狀態。
- [x] **1.4 `Comp` 封裝為可求值介面**：將現有 Composition 抽象為統一的 `FrameProvider` 介面，使其可同時被 Timeline（Pull）與 Live Graph（Push）呼叫。
- [x] **1.5 幀預算監控 HUD**：在 Live 模式的 Preview HUD 顯示即時算圖耗時（如 `4.2ms / 16.6ms`），超過 16.6ms 數值轉橘紅。

* **⚠️ 注意事項**：
  * 切換模式時**絕對不能**卸載或重置正在運行的資產狀態，只切換 UI 佈局與時鐘驅動策略。
  * `LiveTicker` 不可直接阻塞 MyGo 的 UI 主執行緒，渲染結果透過 Double Buffer 交換給 Preview 視窗。
* **🧪 必備測試**：
  * 單元測試：Timeline 處於 `Paused` 狀態時，驗證 `LiveTicker` 依然穩定以 60Hz 推進 `MasterClock` 並觸發求值。
  * 效能測試：空載 60Hz 運行 5 分鐘，GC 暫停時間（Pause）必須小於 1ms。
* **✅ 驗收 Check**：
  * [ ] 切到 Studio 模式時，畫面上看不到任何導播、Cue 或 Spout 雜訊。
  * [ ] 切到 Live 模式時，Timeline 按暫停，畫面上的即時時鐘/LFO 依然流暢在動。

---

### Phase 2: 統一節點引擎（`TOP / CHOP`）、Comp 外露介面與 Rig 打包
> 讓 MG 與即時視覺真正互通，並能把 Comp 變成可現場改字換圖的複用模板。

- [x] **2.1 統一節點資料模型 (`internal/graph`)**：實作 DAG 拓撲排序與循環依賴偵測（Cycle Detection），定義 `TOP`（影像紋理）與 `CHOP`（浮點數/字串/觸發訊號）兩種接點。
- [x] **2.2 Studio 局部 `Sub-Patch 特效`**：允許在 Studio 模式的單一圖層上掛載一個小型節點特效（輸入該圖層像素，輸出處理後像素），不強制全圖層 1:1 節點化。
- [x] **2.3 Comp 外露介面（`ExposedParams` + `CompInstance` Overrides）**：
  - [x] 在 Studio 的 Inspector 屬性旁新增 `Expose to Live` 一鍵外露按鈕，將內部圖層屬性（文字、顏色、圖片/影片來源、數值、Trigger）綁定至 `Comp.ExposedParams`。
  - [x] 實作 `CompInstance` 覆寫求值機制：同一個 Comp 模板在 Live 模式可實例化多次，各自持有獨立 `Overrides`（修改模板曲線時所有實例同步更新）。
  - [x] **Media 外露升級**：被外露為 `media` 型別的圖層，在 Live 模式的 `CompTOP` 上自動長出對應的 **TOP 影像輸入針腳**（可直接接擷取卡或其他節點畫面）。
- [x] **2.4 核心橋接節點**：
  - [x] `CompTOP`（支援 `CompInstance` 覆寫與動態外露針腳）
  - [x] `CompositeTOP` / `TransformTOP`（基礎合成與變形）
  - [x] `AudioFFTCHOP`（即時音訊頻譜分析）
  - [x] `LFOCHOP` / `OSCMIDICHOP`（接收外部 UDP OSC/控制器訊號）
  - [x] `DataCHOP`（接收本地 JSON / HTTP POST `/data/<nodeID>` 即時數據）
- [x] **2.5 `goja` 表達式雙向橋接**：在 `goja` 暴露 `chop(nodeName, channel)`，讓任何 Timeline 圖層、遮罩或外掛都能直接吃即時訊號。
- [x] **2.6 `Patch` 獨立視窗 UI**：扁平緊湊節點卡片、平滑貝茲/直角連線、即時訊號流動指示、`Cmd/Ctrl+K` 快速加節點。
- [x] **2.7 Rig 打包系統 (`.pvv-rig`)**：支援將一組節點與 Comp 封裝成黑盒 `RigNode`，僅外露指定參數給 Inspector 與跨模式複用。

* **⚠️ 注意事項**：
  * DAG 必須實作 **Dirty Flag（髒標記）與 Frame Cache**：同一幀內若某個 `CompTOP`（相同實例與 Overrides）被兩個下游節點引用，絕對只能算圖一次。
  * `goja` 呼叫 `chop()` 屬於熱路徑，數值查詢必須走無鎖（atomic）或預存快照，不可在求值時做網路或 I/O 等待。
* **🧪 必備測試**：
  * 單元測試：故意建立 `A -> B -> A` 循環連線，驗證引擎拒絕連線並回報錯誤。
  * 整合測試：同一個「選手名牌 Comp」在節點圖實例化兩次（不同名字與顏色 Override），驗證兩邊獨立渲染且修改原 Comp 動畫時兩者同步生效。
* **✅ 驗收 Check**：
  * [ ] 在 Studio 把一個視訊框 Comp 的佔位圖層外露成 `media`，切到 Live 模式把即時影像接進該針腳，特效框正確套用。
  * [ ] 打包後的 `.pvv-rig` 拖進全新空白專案，只顯示外露參數且運作正常。

---

### Phase 3: 規格化 Web Source（`pvv-web.json` + WebView2 離屏渲染）
> 讓 AI 生成的 HTML/CSS/Canvas/Three.js 變成原生透明圖層，且支援離線逐幀算圖。

- [x] **3.1 制定並凍結 `pvv-web.json` Manifest 規格**：直接對齊 Phase 1 的統一 `ParamSchema`，並支援 `realtime` / `deterministic` 模式宣告。
- [x] **3.2 獨立 WebView2/Edge Offscreen Worker (`web-helper.exe`)**：利用 Windows 原生 Edge/Chromium 無頭實例（透明背景 `a=0` + Job Object），輸出透明 RGBA 幀給主程式。
- [x] **3.3 雙向 `window.pvv` JS Bridge**：
  - [x] 引擎 → 網頁：`window.pvv.onUpdate(params, frame, time)`、`window.pvv.onTrigger(id)`。
  - [x] 網頁 → 引擎：`window.pvv.emit(event, payload)`。
- [x] **3.4 離線確定性算圖接管（Deterministic Mode）**：在離線輸出時，注入腳本攔截網頁的 `requestAnimationFrame`、`performance.now()` 與 `Date.now()`，由引擎逐幀步進並等待網頁回傳 `frameReady`（附 5 秒超時熔斷）後才擷取像素。
- [x] **3.5 自動生成 Inspector UI**：拖入含 `pvv-web.json` 的資料夾後，自動在 Inspector 生成對應控制項，全數支援 Keyframe 與 `goja`。

* **⚠️ 注意事項**：
  * WebView2 預設背景是不透明白色，必須明確設定 `DefaultBackgroundColor` Alpha 為 `0`，且確保輸出為 Premultiplied Alpha 避免黑邊。
  * 離線算圖若網頁卡死未回傳 `frameReady`，必須有超時熔斷（例如 5 秒），防止算圖任務無限掛起。
* **🧪 必備測試**：
  * 建立標準測試網頁（移動方塊 + 透明背景 + 文字參數），在 Studio 模式匯出 60fps MP4，逐幀比對移動距離完全等速、無跳幀、Alpha 邊緣無黑框。
* **✅ 驗收 Check**：
  * [ ] 隨便叫 AI 照 `pvv-web.json` 寫一個計分板 HTML，直接拖進 `pvvviutls`，不改一行主程式就能調參、打關鍵影格、且正確疊在影片上。

---

### Phase 4: 設計稿（PSD/SVG）與 AviUtl 原生生態強相容
> 補齊從設計軟體（PS / Affinity / AI）到 PV/MG 製作的完整閉環，並吃下 AviUtl 生態。

- [x] **4.1 PSD / PSB 匯入與熱重載（Zero-CGO）**：
  - [x] 整合純 Go `github.com/oov/psd` 解析器，還原各圖層 Bounding Box 座標、不透明度、混合模式（Multiply / Screen / Overlay / Add）。
  - [x] 支援群組（Folder）匯入選項：「展開為帶縮排圖層」或「自動轉為 Pre-Comp」。
  - [x] 實作 **剪裁遮色片（Clipping Mask）** 對應至基底圖層 Alpha Track Matte。
  - [x] 實作 **Layer ID 檔案熱重載（`PSDWatcher`）**：外部修改 `.psd` 存檔後，原地替換對應像素紋理，**完整保留時間軸 Keyframe、遮罩與外掛特效**。
- [x] **4.2 SVG 向量路徑匯入**：解析 SVG `<path>` 轉為原生 Pen Path / Mask 頂點，支援無損縮放與路徑動畫。
- [x] **4.3 AviUtl 時間軸原生機制補齊**：
  - [x] **中間點（Midpoints）**：單一 Clip 內多段獨立緩動曲線與數值插值。
  - [x] **濾鏡物件（Filter Object）**：獨立放置於時間軸，對指定範圍圖層統一套用特效。
  - [x] **群組控制（Group Control）** 與 **2.5D 相機控制（Camera Control）**（含半透明深度排序）。
  - [x] **進階文字物件**：控制字元（變色、字級偏移）、逐字個別物件化、Color Emoji。
- [x] **4.4 Lua 腳本相容層 (`lua-helper.exe`)**：獨立 Worker 實作核心 `obj.*` API（`draw`、`effect`、`load`、`copybuffer`、`getpixel`/`putpixel`），並解析 `--track`/`--check`/`--color` 自動生成 Inspector 控制項。
- [x] **4.5 AviUtl2 Plugin SDK 宿主 (`aviutl2-helper.exe`)**：獨立 Worker 安全載入並探測 `.auf2` / `.aui2` 外掛。
- [x] **4.6 `.exo` / AviUtl2 物件匯入器**：將既有 AviUtl 物件片段轉為原生 Clip 與參數。

* **⚠️ 注意事項**：
  * PSD 匯入時必須依 Bounding Box 裁切儲存紋理以省 RAM；文字與智慧型物件初期直接吃 PSD 內建的快取點陣圖。
* **🧪 必備測試**：
  * 匯入含「多層群組 + Clipping Mask + Multiply 陰影」的測試 `.psd`，確認渲染結果與 Photoshop 匯出 PNG 誤差極低；修改外部 `.psd` 存檔後驗證熱重載不破壞既有 Keyframe。
  * 找 5 個日本社群常用 `.anm2` / `.lua` 腳本，驗證能無報錯載入並正確渲染。
* **✅ 驗收 Check**：
  * [ ] 拖入 `.psd` 即可直接開剪立繪/排版動態，改稿存檔免重新匯入。
  * [ ] 拖入 `.anm2` 腳本後，Inspector 自動長出對應拉桿且拉動不閃退。

---

### Phase 5: OBS / vMix 廣播中間層與 Arena 投影輸出
> 打通現場製播與實體空間投影的最後一哩路。

- [x] **5.1 廣播級狀態機（In / Loop / Out Cue Points）**：在 Timeline 上標記 `In`、`Loop`、`Out` 區段；支援 `Take`（進場並停在 Loop）與 `Off`（從當前幀無縫播完退場）。
- [x] **5.2 Spout2 零延遲輸出（帶完整 Alpha）**：實作 `SpoutOutputNode` 與 `SpoutInputNode`（純 Go Windows Named Shared Memory RGBA8+Alpha），已接通 Live Graph 與 OBS/vMix 橋接。
- [x] **5.3 內建 OBS WebSocket Client**：支援連線本機或區網 OBS，實作 **即時可編輯 Stinger 轉場**（播到 `CutPoint` 自動觸發 OBS 切場，含 Cut Offset 延遲補償）。
- [x] **5.4 Show Control / Cue 總控面板（Web Control Surface）**：支援一鍵觸發 `TAKE`/`OFF` 與 Tap Tempo，並開放本地 **Web Control Surface (`http://<IP>:47821/control`)**（自動讀取 `ExposedParams` 生成手機/平板遙控頁）。
- [x] **5.5 Arena 投影切片與變形（`WarpSlice` 4 點透視 Homography + 邊緣融合）**：實作多組 Slice 的 4 點透視變形（Homography）與 Gamma 邊緣融合（Edge Blending）。

* **⚠️ 注意事項**：
  * OBS WebSocket 切場與 Stinger `CutPoint` 之間存在約 1～2 幀延遲，必須提供 **Cut Offset（ms/frame）** 微調參數。
  * 投影輸出視窗必須鎖定 DPI Scaling，避免 Windows 125%/150% 縮放導致投影切邊或模糊。
* **🧪 必備測試**：
  * 同時開啟 `pvvviutls` 與 OBS，透過 Spout2 接收 1080p/60fps 透明動態字卡連續跑 30 分鐘，確認零掉幀、無 Alpha 異常。
* **✅ 驗收 Check**：
  * [ ] 用手機連上 `http://<IP>:47821/control`，點按鈕能即時改寫 OBS 畫面上的動態字卡（`ExposedParams`）並觸發進退場。
  * [ ] 外接第二螢幕開啟全螢幕投影輸出，拖動 4 個角點可即時對齊牆面斜角。

---

### Phase 6: Zero-CGO GPU 加速管線（D3D11）與 TiXL / ISF 即時 Shader 生態
> 解除 CPU 記憶體頻寬瓶頸，並透過資料驅動 Shader 載入器瞬間擴充 60fps 即時節點庫。

- [x] **6.1 純 Go D3D11 合成後端基礎 (`internal/gpu`)**：透過 `syscall` / COM 呼叫 Direct3D 11 與 `d3dcompiler_47.dll`，內建 COM 資源 Leak Detector（50 次生命週期測試零洩漏）。
- [x] **6.2 異質零拷貝與硬體解碼/編碼橋接**：CPU Worker（`fx-helpers` / `ec-helper`）維持 Shared Memory；FFmpeg 支援 GPU 硬解（`d3d11va`/`dxva2`/`cuda`/`qsv`）與硬編（`h264_nvenc`/`h264_amf`/`h264_qsv`）。
- [x] **6.3 通用 `HLSLShaderNode`（支援熱重載）與高頻 CC / SDF Shaders (`shaders/`)**：
  - [x] 實作通用 HLSL 載入器（`internal/shader`），自動解析 `cbuffer` 變數映射至統一 `ParamSchema` 並支援 <100ms 存檔熱重載（語法錯誤僅標紅節點不閃退）。
  - [x] 打包並編譯驗證高頻 HLSL/ISF 特效（`light_sweep.hlsl`、`repetile.hlsl`、`radial_fast_blur.hlsl`、`kaleida.hlsl`、`lens_distortion.hlsl`、`sdf_neon_rings.hlsl`、`plasma_flow.isf`）。
- [x] **6.4 `ISFNode`（Interactive Shader Format）與 `FeedbackTOP`**：
  - [x] 支援載入業界通用 ISF Shader（JSON 標頭自動映射 `ParamSchema`），已接通 Live Graph 與 Inspector。
  - [x] 實作 **Ping-Pong 雙緩衝 `FeedbackTOP`**（支援 Decay、Zoom、Shift、Blend 與 Reset Trigger），解鎖殘影與生成式視覺。
- [x] **6.5 高負載穩定性浸泡測試 (`TestLiveGraphHighLoadSoakStability`)**：模擬 Live 模式高負載（2 個 `CompTOP` + `Composite` + `Feedback` + `HLSL Shader` + `Projection Warp` + `SpoutOutput` + `AudioFFT` + `LFO`）連續運行 240 幀，驗證平均幀耗時 ~8ms (<16.6ms) 且零記憶體洩漏。

* **⚠️ 注意事項**：
  * D3D11 資源（Texture、SRV、RTV）沒有 Go GC 幫忙回收，必須嚴格配對 `Release()`，並在 Debug 模式內建資源計數器（Leak Detector）。
* **🧪 必備測試**：
  * Debug 模式下開啟/關閉專案 50 次，驗證 D3D11 活躍物件計數歸零，VRAM 完整釋放。
  * 修改 `shaders/` 內任一 `.hlsl` 檔並存檔，驗證畫面於 100ms 內無縫熱重載，語法錯誤時僅標紅節點不閃退。
* **✅ 驗收 Check**：
  * [ ] 1080p/60fps 多層即時合成 + Feedback + Spout2 輸出時，CPU 佔用率低於 15%，Frame Time 穩定低於 8ms。

---

## 5. Package Map & Build Commands
| Package | Responsibility |
| :--- | :--- |
| `cmd/avvvi` | Main GUI binary (`pvvviutls.exe`, `-H windowsgui`), embedded RPC (`/rpc`) + MCP (`/mcp`) |
| `cmd/avvvi-cli` | Standalone CLI client (`pvvviutls-cli.exe`) targeting `127.0.0.1:47821` |
| `cmd/avvvi-mcp` | Stdio MCP bridge (`pvvviutls-mcp.exe`) with automatic headless fallback |
| `internal/engine` | Deterministic evaluator, `FramePool`, RAM `FrameCache`, `video_decode.go`, Goja `expression.go`, `masks_effects.go`, `optics_3d.go`, `text_render.go`, `shape_render.go`, `node_ops.go`, multi-comp & `CollectProjectFiles` |
| `internal/ipc` | Out-of-process `fx-helpers` (`protocol: 1`) supervisor (`aex-helper`, `ofx-helper`, `ec-helper`), `CREATE_NO_WINDOW`, Windows Job Object, `FrameRingBuffer` |
| `internal/export` | Pull-model deterministic FFmpeg exporter (`h264`, `vp9`, `prores`, `gif`, `png_seq`) with bounded channel backpressure, cancel cleanup & Job Object |
| `internal/plugins` | Auto-discovery registry for `plugins/`, `scripts/`, and global system OpenFX scan |
| `internal/importer` | Pure-Go `.aep`/`.aepx` and `.exo`/`.object` importers |
| `internal/script` | `.anm2`/`.anm`/`.lua` header parser (`--track`, `--check`, `--color`) |
| `internal/i18n` | Pure single-language localization (`en` default, `zh-TW`, `ja`) |
| `internal/control` | Localhost JSON-RPC (`/rpc`), embedded MCP HTTP endpoint (`/mcp`), and health check (`/health`) |
| `internal/ui/theme` | WinUI 3 Fluent 2 design tokens (`tokens.go`) and 16×16 Fluent SVG icons (`icons.go`) |
| `internal/ui/components` | Live 120Hz `ScrubbableInput`, `FluentColorPickerKeyable`, overflow-safe `FluentWindowTitleBar`, Command Palette |
| `internal/ui/windows` | Studio & Live panels (`Timeline`, `Preview`, `Patch`, `Inspector`, `Project`, `Effects`, `Curves & Align`, `Typo`, `Playback`, `Start`, `Composition Settings`, `Export`, `Settings`, `Docked`) |

```powershell
$env:CGO_ENABLED="0"
go vet ./...
go test ./...
go build -ldflags="-H windowsgui" -o pvvviutls.exe ./cmd/avvvi
go build -o pvvviutls-cli.exe ./cmd/avvvi-cli
go build -o pvvviutls-mcp.exe ./cmd/avvvi-mcp
```
