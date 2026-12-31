<p align="center">
  <img src="docs/icon.png" alt="PVVVIUTLS" width="160" height="160" />
</p>

<h1 align="center">PVVVIUTLS</h1>

<p align="center">
  <a href="README.md">English</a> &nbsp;·&nbsp;
  <a href="README.zh-TW.md">繁體中文</a> &nbsp;·&nbsp;
  <a href="README.ja.md"><strong>日本語</strong></a> &nbsp;·&nbsp;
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
  <strong>Go + MyGo 製・Zero-CGO ネイティブ Windows 11 モーショングラフィックス、ライブノード、配信＆プロジェクションマッピングスタジオ。</strong><br/>
  Zero Electron・Zero CGO・テレメトリなし。`.aex` / OpenFX / 286種 CC エフェクト / Web Source / Lua / AviUtl2 を外部プロセス隔離で安全実行。
</p>

<p align="center">
  <img src="docs/preview.png" alt="PVVVIUTLS ワークスペース" width="100%" />
</p>

---

## `alpha0.2` の主な新機能

- **Studio / Live デュアルモード＆独立 Mode Bar**：Pull 型タイムライン編集（`Studio`）と 60Hz Push 型ライブ演出（`Live`）を独立パネルから即座に切替可能。`MasterClock`、Tap Tempo、`ms / 16.6ms` フレーム予算 HUD を搭載。
- **統合 Live Graph＆コンポジション公開（`Expose to Live`）**：任意レイヤーのプロパティや `media` を公開し、同一コンポジションを複数インスタンス化して個別 Override 可能。Ping-Pong **`Feedback`**、**`HLSL / ISF Shader`** ホットリロード（`shaders/`）、**`Spout2`** 透過入出力、**`Audio FFT`**、**`LFO`**、**`OSC / MIDI`**、**`Data Feed`**、`.pvv-rig` パッケージングに対応。
- **インタラクティブ・プロジェクションマッピング**：専用 **`Projection Mapping`** エディタ（`Input Selection` クロップ + `Output Transform` 4点ホモグラフィ + 4辺ソフトエッジブレンド + テストカード＆グリッド）と **Per-Monitor DPI Aware** フルスクリーン出力（投影面上で直接4角ドラッグ調整可能）。
- **286種オープンソース CC エフェクト（`ec-helper.exe`）、Web Source（`pvv-web.json`）、PSD/SVG ホットリロード**：透明背景 HTML/Canvas/Three.js の決定論的オフライン書き出し、PSD クリッピングマスク＆外部保存ホットリロード、Lua (`lua-helper.exe`)・AviUtl2 (`aviutl2-helper.exe`) ワーカーに対応。
- **タイムライン編集強化＆メモリ／GPU 最適化**：**Ripple Cut (`Q` / `W`)**、**Ripple Delete (`Shift+Del`)**、**マグネット吸着 (`Snap` / `Alt+S`)**、クリップ端リサイズカーソル（`↔`）、GPU ハードウェアデコード／H.264 エンコード、停止時自動 RAM 解放＆ワンクリック **`RAM · Free`**。
- **配信ミドルウェア＆モバイル Web リモコン**：`In / Loop / Out` Cue、OBS WebSocket v5 連携、`http://<IP>:47821/control` からスマホ／タブレットでリアルタイム操作可能。

---

## ダウンロード

**[GitHub Releases](https://github.com/Batkixni/pvvviutls/releases)** から **`PVVVIUTLS-alpha0.2-windows-amd64.zip`** を取得し、`ffmpeg` / `ffprobe` が `PATH` にある環境で **`pvvviutls.exe`** を起動してください。

## ソースからビルド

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

## ライセンス

本プロジェクトは **[Mozilla Public License 2.0 (MPL-2.0)](LICENSE)** の下で公開されています。
