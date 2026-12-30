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
  <img src="https://shieldcn.dev/badge/Version-alpha0.1-60CDFF.svg" alt="alpha0.1" />
  <img src="https://shieldcn.dev/badge/Go-1.24+_Zero--CGO-00ADD8.svg" alt="Go 1.24+ Zero-CGO" />
  <img src="https://shieldcn.dev/badge/UI-MyGo_Fluent_2-60CDFF.svg" alt="MyGo Native UI" />
  <img src="https://shieldcn.dev/badge/Platform-Windows_11_x64-3F3F46.svg" alt="Windows 11 x64" />
  <a href="LICENSE"><img src="https://shieldcn.dev/badge/License-MPL--2.0-F59E0B.svg" alt="MPL-2.0 License" /></a>
</p>

<p align="center">
  <strong>Go + MyGo 製・100% ネイティブのモーショングラフィックス合成、タイムライン＆ライブノードスタジオ。</strong><br/>
  Zero Electron・Zero CGO・テレメトリなし。外部プロセス隔離による `.aex` / OpenFX プラグイン対応。
</p>

<p align="center">
  <img src="docs/preview.png" alt="PVVVIUTLS ワークスペース" width="100%" />
</p>

---

## 主な特徴

- **100% ネイティブ性能（Zero-CGO）**：Go + [MyGo](https://github.com/egoist/mygo) による Windows 11 Fluent 2 / Mica ネイティブ UI。マルチウィンドウとカスタム可能なシングルウィンドウを自在に切替可能。
- **無制限マルチプレビュー＆直接操作**：複数のコンポジションや素材を独立ウィンドウで同時プレビュー。マウスホイール拡大縮小、中ボタンドラッグ移動、移動／拡縮／回転／3D ギズモに対応。
- **スタック可能なエフェクト・調整レイヤー・マスク**：内蔵エフェクトおよび `.aex` / システム **OpenFX（`.ofx.bundle`）** をレイヤーや調整レイヤーへドラッグ＆ドロップで複数適用可能。`Rect` / `Ellipse` / `Path` マスクもキーフレーム対応。
- **フル JavaScript エクスプレッション（`goja`）**：`wiggle`、`loopOut`/`loopIn`、`linear`/`ease`、`posterizeTime`、`thisComp`、`thisLayer`、`effect(name)(param)` 等を完全サポート。
- **自動保存（Atomic Auto-Save）＆内蔵 CLI / MCP**：初回 `.pvv` 保存以降は全操作を自動で安全に保存。`127.0.0.1:47821` の RPC / MCP で AI エージェントから直接制御可能。

---

## ダウンロード

**[GitHub Releases](https://github.com/Batkixni/pvvviutls/releases)** から **`PVVVIUTLS-alpha0.1-windows-amd64.zip`** を取得し、`ffmpeg` / `ffprobe` が `PATH` にある環境で **`pvvviutls.exe`** を起動してください。

## ソースからビルド

```powershell
git clone https://github.com/Batkixni/pvvviutls.git
cd pvvviutls
$env:CGO_ENABLED = "0"
go test ./...
go build -ldflags="-H windowsgui" -o pvvviutls.exe ./cmd/avvvi
go build -o pvvviutls-cli.exe ./cmd/avvvi-cli
go build -o pvvviutls-mcp.exe ./cmd/avvvi-mcp
```

## ライセンス

本プロジェクトは **[Mozilla Public License 2.0 (MPL-2.0)](LICENSE)** の下で公開されています。
