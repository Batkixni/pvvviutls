package websource

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"avvvi/internal/param"
)

// RenderMode controls whether a Web Source runs free-running or frame-stepped deterministically.
type RenderMode string

const (
	ModeRealtime      RenderMode = "realtime"
	ModeDeterministic RenderMode = "deterministic"
)

// Manifest is the frozen `pvv-web.json` contract aligned 1:1 with Phase 1 Unified ParamSchema.
type Manifest struct {
	SchemaVersion  int                `json:"schema_version"`
	ID             string             `json:"id"`
	Name           string             `json:"name"`
	Entry          string             `json:"entry"`
	Width          int                `json:"width,omitempty"`
	Height         int                `json:"height,omitempty"`
	FPS            float64            `json:"fps,omitempty"`
	Mode           RenderMode         `json:"mode,omitempty"`
	Transparent    *bool              `json:"transparent,omitempty"`
	FrameTimeoutMS int                `json:"frame_timeout_ms,omitempty"`
	Params         []param.Descriptor `json:"params,omitempty"`
}

// IsTransparent reports whether the Web Source renders with transparent alpha (default true).
func (m *Manifest) IsTransparent() bool {
	if m == nil || m.Transparent == nil {
		return true
	}
	return *m.Transparent
}

// ParamSchema returns the Manifest's parameters as a validated unified param.Schema.
func (m *Manifest) ParamSchema() param.Schema {
	return param.Schema{
		Version: m.SchemaVersion,
		Params:  m.Params,
	}
}

// rawManifest allows ergonomic JSON defaults in `pvv-web.json` (e.g. `"default": "T1"`,
// `"default": 42`, `"default": "#60CDFF"`) in addition to full `param.Value` objects.
type rawParamDesc struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Kind        string   `json:"type"`
	Group       string   `json:"group,omitempty"`
	Unit        string   `json:"unit,omitempty"`
	Description string   `json:"description,omitempty"`
	Default     any      `json:"default,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	Step        float64  `json:"step,omitempty"`
	Options     []string `json:"options,omitempty"`
}

type rawManifest struct {
	SchemaVersion  int            `json:"schema_version"`
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Entry          string         `json:"entry"`
	Width          int            `json:"width,omitempty"`
	Height         int            `json:"height,omitempty"`
	FPS            float64        `json:"fps,omitempty"`
	Mode           RenderMode     `json:"mode,omitempty"`
	Transparent    *bool          `json:"transparent,omitempty"`
	FrameTimeoutMS int            `json:"frame_timeout_ms,omitempty"`
	Params         []rawParamDesc `json:"params,omitempty"`
}

// LoadManifest loads and validates a `pvv-web.json` from either a directory or manifest file path.
// Returns the parsed Manifest, the resolved absolute entry HTML path, and any error.
func LoadManifest(dirOrFile string) (*Manifest, string, error) {
	p := strings.TrimSpace(dirOrFile)
	if p == "" {
		return nil, "", fmt.Errorf("empty web source path")
	}
	fi, err := os.Stat(p)
	if err != nil {
		return nil, "", err
	}
	manifestPath := p
	baseDir := filepath.Dir(p)
	if fi.IsDir() {
		baseDir = p
		manifestPath = filepath.Join(p, "pvv-web.json")
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, "", fmt.Errorf("read pvv-web.json: %w", err)
	}
	var rm rawManifest
	if err := json.Unmarshal(raw, &rm); err != nil {
		return nil, "", fmt.Errorf("parse pvv-web.json: %w", err)
	}
	if rm.SchemaVersion <= 0 {
		rm.SchemaVersion = 1
	}
	if strings.TrimSpace(rm.Entry) == "" {
		rm.Entry = "index.html"
	}
	if strings.TrimSpace(rm.Name) == "" {
		rm.Name = filepath.Base(baseDir)
	}
	if strings.TrimSpace(rm.ID) == "" {
		rm.ID = strings.ToLower(strings.ReplaceAll(rm.Name, " ", "_"))
	}
	if rm.Width <= 0 {
		rm.Width = 1920
	}
	if rm.Height <= 0 {
		rm.Height = 1080
	}
	if rm.FPS <= 0 {
		rm.FPS = 60
	}
	if rm.Mode == "" {
		rm.Mode = ModeDeterministic
	}
	if rm.Mode != ModeRealtime && rm.Mode != ModeDeterministic {
		return nil, "", fmt.Errorf("unsupported pvv-web.json mode %q", rm.Mode)
	}
	if rm.FrameTimeoutMS <= 0 {
		rm.FrameTimeoutMS = 5000
	}

	descs := make([]param.Descriptor, 0, len(rm.Params))
	for i, rp := range rm.Params {
		k := param.Kind(strings.ToLower(strings.TrimSpace(rp.Kind)))
		if !k.Valid() {
			return nil, "", fmt.Errorf("param[%d] (%q): invalid type %q", i, rp.ID, rp.Kind)
		}
		var defVal param.Value
		if rp.Default != nil {
			// Support either a structured param.Value map or ergonomic primitive default.
			if m, ok := rp.Default.(map[string]any); ok && m["kind"] != nil {
				b, _ := json.Marshal(m)
				_ = json.Unmarshal(b, &defVal)
				defVal.Kind = k
			} else {
				coerced, cerr := param.CoerceJSONValue(k, rp.Default)
				if cerr != nil {
					return nil, "", fmt.Errorf("param %q default: %w", rp.ID, cerr)
				}
				defVal = coerced
			}
		} else {
			defVal = param.Value{Kind: k}
		}
		name := rp.Name
		if name == "" {
			name = rp.ID
		}
		d := param.Descriptor{
			ID:          rp.ID,
			Name:        name,
			Kind:        k,
			Group:       rp.Group,
			Unit:        rp.Unit,
			Description: rp.Description,
			Default:     defVal,
			Min:         rp.Min,
			Max:         rp.Max,
			Step:        rp.Step,
			Options:     rp.Options,
		}
		d.Default = d.Clamp(d.Default)
		descs = append(descs, d)
	}

	mf := &Manifest{
		SchemaVersion:  rm.SchemaVersion,
		ID:             rm.ID,
		Name:           rm.Name,
		Entry:          rm.Entry,
		Width:          rm.Width,
		Height:         rm.Height,
		FPS:            rm.FPS,
		Mode:           rm.Mode,
		Transparent:    rm.Transparent,
		FrameTimeoutMS: rm.FrameTimeoutMS,
		Params:         descs,
	}
	if err := mf.ParamSchema().Validate(); err != nil {
		return nil, "", fmt.Errorf("invalid pvv-web.json schema: %w", err)
	}
	entryPath, err := filepath.Abs(filepath.Join(baseDir, mf.Entry))
	if err != nil {
		return nil, "", err
	}
	if _, err := os.Stat(entryPath); err != nil {
		return nil, "", fmt.Errorf("web source entry %q not found: %w", entryPath, err)
	}
	return mf, entryPath, nil
}
