package engine

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"golang.org/x/image/font/sfnt"
)

// SystemFontEntry describes a single installed OS font family and its backing file path.
type SystemFontEntry struct {
	Family string
	Path   string
}

var (
	sysFontsOnce sync.Once
	sysFontsList []SystemFontEntry
	sysFontsMap  map[string]string
)

func scanSystemFontsOnce() {
	sysFontsOnce.Do(func() {
		sysFontsMap = make(map[string]string, 256)
		dirs := []string{}
		if wd := os.Getenv("WINDIR"); wd != "" {
			dirs = append(dirs, filepath.Join(wd, "Fonts"))
		} else {
			dirs = append(dirs, `C:\Windows\Fonts`)
		}
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			dirs = append(dirs, filepath.Join(local, "Microsoft", "Windows", "Fonts"))
		}

		// Prefer Regular weights over Bold/Italic when multiple files share one family name.
		isRegular := func(sub string) bool {
			sl := strings.ToLower(strings.TrimSpace(sub))
			return sl == "" || sl == "regular" || sl == "normal" || sl == "book" || sl == "medium"
		}
		regularSet := make(map[string]bool, 256)

		var buf sfnt.Buffer
		registerFont := func(f *sfnt.Font, path string) {
			fam, err := f.Name(&buf, sfnt.NameIDFamily)
			if err != nil || strings.TrimSpace(fam) == "" {
				return
			}
			fam = strings.TrimSpace(fam)
			sub, _ := f.Name(&buf, sfnt.NameIDSubfamily)
			reg := isRegular(sub)
			if _, exists := sysFontsMap[fam]; !exists || (reg && !regularSet[fam]) {
				sysFontsMap[fam] = path
				if reg {
					regularSet[fam] = true
				}
			}
		}

		for _, dir := range dirs {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, de := range entries {
				if de.IsDir() {
					continue
				}
				lower := strings.ToLower(de.Name())
				if !strings.HasSuffix(lower, ".ttf") && !strings.HasSuffix(lower, ".otf") && !strings.HasSuffix(lower, ".ttc") {
					continue
				}
				full := filepath.Join(dir, de.Name())
				raw, err := os.ReadFile(full)
				if err != nil || len(raw) < 64 {
					continue
				}
				if strings.HasSuffix(lower, ".ttc") {
					if col, err := sfnt.ParseCollection(raw); err == nil {
						limit := col.NumFonts()
						if limit > 8 {
							limit = 8
						}
						for i := 0; i < limit; i++ {
							if f, err := col.Font(i); err == nil {
								registerFont(f, full)
							}
						}
					}
				} else {
					if f, err := sfnt.Parse(raw); err == nil {
						registerFont(f, full)
					}
				}
			}
		}

		// Ensure curated fallback families are always present at top if installed
		sysFontsList = make([]SystemFontEntry, 0, len(sysFontsMap))
		for fam, path := range sysFontsMap {
			sysFontsList = append(sysFontsList, SystemFontEntry{Family: fam, Path: path})
		}
		sort.Slice(sysFontsList, func(i, j int) bool {
			return strings.ToLower(sysFontsList[i].Family) < strings.ToLower(sysFontsList[j].Family)
		})
		if len(sysFontsList) == 0 {
			for _, fam := range AvailableFontFamilies {
				sysFontsList = append(sysFontsList, SystemFontEntry{Family: fam})
			}
		}
	})
}

// ListSystemFonts returns all TrueType/OpenType font families installed on the system, sorted alphabetically.
func ListSystemFonts() []SystemFontEntry {
	scanSystemFontsOnce()
	return sysFontsList
}

// SystemFontPath returns the installed .ttf/.otf/.ttc path for family (case-insensitive fallback).
func SystemFontPath(family string) string {
	scanSystemFontsOnce()
	if p, ok := sysFontsMap[family]; ok {
		return p
	}
	lower := strings.ToLower(strings.TrimSpace(family))
	for k, v := range sysFontsMap {
		if strings.ToLower(k) == lower {
			return v
		}
	}
	return ""
}
