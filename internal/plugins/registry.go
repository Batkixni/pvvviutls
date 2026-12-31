package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ExtensionKind classifies a discovered plugin or script extension.
type ExtensionKind string

const (
	ExtAEX    ExtensionKind = "aex"     // After Effects .aex / .plugin (out-of-process aex-helper)
	ExtOFX    ExtensionKind = "ofx"     // OpenFX .ofx (out-of-process ofx-helper)
	ExtEC     ExtensionKind = "ec"      // Built-in Rust CC effects library (out-of-process ec-helper)
	ExtAUF2   ExtensionKind = "auf2"    // AviUtl2 .auf2 / .aui2 / .auo2 (out-of-process aviutl2-helper)
	ExtScript ExtensionKind = "script"  // AviUtl / AviUtl2 Lua script (.anm2 / .anm / .obj2 / .lua)
	ExtCustom ExtensionKind = "pvvfx"   // PVVVIUTLS declarative custom operator (.pvvfx.json)
)

// Extension describes a single auto-discovered external plugin or script.
type Extension struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Kind        ExtensionKind `json:"kind"`
	Category    string        `json:"category"`
	Path        string        `json:"path"`
	Description string        `json:"description,omitempty"`
}

// Registry discovers and indexes drop-in plugins (plugins/) and scripts (scripts/)
// so PVVVIUTLS stays ultra-lightweight at its core while staying infinitely extensible
// like AviUtl and After Effects.
type Registry struct {
	SearchDirs []string
	Items      []Extension
}

// NewRegistry creates a Registry scanning standard PVVVIUTLS directories.
func NewRegistry(dirs ...string) *Registry {
	if len(dirs) == 0 {
		dirs = []string{"plugins", "scripts"}
		if exe, err := os.Executable(); err == nil {
			base := filepath.Dir(exe)
			dirs = append(dirs, filepath.Join(base, "plugins"), filepath.Join(base, "scripts"))
		}
	}
	r := &Registry{SearchDirs: dirs}
	r.Scan()
	return r
}

// Scan refreshes all discovered plugins and scripts from disk safely (never fails on missing dirs).
func (r *Registry) Scan() []Extension {
	seen := map[string]bool{}
	var found []Extension

	for _, dir := range r.SearchDirs {
		absDir, err := filepath.Abs(dir)
		if err != nil {
			absDir = dir
		}
		if _, err := os.Stat(absDir); err != nil {
			continue
		}
		_ = filepath.WalkDir(absDir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			lower := strings.ToLower(d.Name())
			var kind ExtensionKind
			var cat string
			switch {
			case strings.HasSuffix(lower, ".aex"), strings.HasSuffix(lower, ".plugin"):
				kind, cat = ExtAEX, "AEX Plugins"
			case strings.HasSuffix(lower, ".ofx"):
				kind, cat = ExtOFX, "OpenFX"
			case strings.HasSuffix(lower, ".auf2"), strings.HasSuffix(lower, ".aui2"), strings.HasSuffix(lower, ".auo2"):
				kind, cat = ExtAUF2, "AUF2 Plugins"
			case strings.HasSuffix(lower, ".anm2"), strings.HasSuffix(lower, ".anm"), strings.HasSuffix(lower, ".obj2"), strings.HasSuffix(lower, ".lua"):
				kind, cat = ExtScript, "Script"
			case strings.HasSuffix(lower, ".pvvfx.json"):
				kind, cat = ExtCustom, "Operator"
			default:
				return nil
			}
			cleanPath := filepath.Clean(path)
			if seen[cleanPath] {
				return nil
			}
			seen[cleanPath] = true

			name := strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
			desc := ""
			if kind == ExtCustom {
				name = strings.TrimSuffix(d.Name(), ".pvvfx.json")
				if raw, rerr := os.ReadFile(cleanPath); rerr == nil {
					var meta struct {
						Name        string `json:"name"`
						Category    string `json:"category"`
						Description string `json:"description"`
					}
					if json.Unmarshal(raw, &meta) == nil {
						if meta.Name != "" {
							name = meta.Name
						}
						if meta.Category != "" {
							cat = meta.Category
						}
						desc = meta.Description
					}
				}
			}
			found = append(found, Extension{
				ID:          strings.ToLower(string(kind)) + ":" + name,
				Name:        name,
				Kind:        kind,
				Category:    cat,
				Path:        cleanPath,
				Description: desc,
			})
			return nil
		})
	}

	sort.Slice(found, func(i, j int) bool {
		if found[i].Kind != found[j].Kind {
			return found[i].Kind < found[j].Kind
		}
		return found[i].Name < found[j].Name
	})
	r.Items = found
	return found
}
