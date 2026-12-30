# PVVVIUTLS Plugins & Scripts Drop-in Guide

PVVVIUTLS keeps its core binary ultra-lightweight (`CGO_ENABLED=0`) and extends features cleanly through drop-in plugins and scripts — just like AviUtl and After Effects:

- **`scripts/`** — Drop `.anm2`, `.anm`, `.obj2`, or `.lua` AviUtl/AviUtl2 scripts here (`--track`, `--check` headers auto-generate Inspector controls).
- **`plugins/`** — Drop native plugins here (loaded **Out-of-Process** for zero host crashes):
  - `.aex` / `.plugin` → runs isolated via `bin/aex-helper.exe` (`Batkixni/fx-helpers`)
  - `.ofx` → runs isolated via `bin/ofx-helper.exe` (`Batkixni/fx-helpers`)
  - `.auf2` / `.aui2` / `.auo2` → runs isolated via `aviutl2-helper`
  - `.pvvfx.json` → declarative custom operator preset

Click **`外掛 → 重新掃描外掛與腳本`** or restart PVVVIUTLS to load newly added extensions immediately.
