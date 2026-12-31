package shader

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"avvvi/internal/gpu"
	"avvvi/internal/param"
)

// Kind identifies whether a shader asset is HLSL (.hlsl) or Interactive Shader Format (.fs / .isf).
type Kind string

const (
	KindHLSL Kind = "hlsl"
	KindISF  Kind = "isf"
)

// ISFMeta holds standard ISF JSON header metadata.
type ISFMeta struct {
	Description string   `json:"DESCRIPTION"`
	Credit      string   `json:"CREDIT"`
	Categories  []string `json:"CATEGORIES"`
}

// LoadedShader represents a live-reloading HLSL or ISF shader asset mapped to unified ParamSchema.
type LoadedShader struct {
	mu          sync.RWMutex
	Path        string
	Name        string
	Kind        Kind
	Source      string
	Schema      param.Schema
	ISFMeta     ISFMeta
	Bytecode    []byte
	LastError   string
	ModTime     time.Time
	ReloadCount int
}

var (
	cbufferBlockRe = regexp.MustCompile(`(?s)cbuffer\s+\w+[^{]*\{([^}]*)\}`)
	cbufferVarRe   = regexp.MustCompile(`^\s*(float4|float3|float2|float|int|uint|bool)\s+([A-Za-z_]\w*)\s*;(.*)$`)
	annoMinRe      = regexp.MustCompile(`@min\s+(-?[0-9.]+)`)
	annoMaxRe      = regexp.MustCompile(`@max\s+(-?[0-9.]+)`)
	annoDefRe      = regexp.MustCompile(`@default\s+(-?[0-9.]+)`)
	isfHeaderRe    = regexp.MustCompile(`(?s)/\*\s*(\{.*?\})\s*\*/`)
)

func isBuiltinUniform(name string) bool {
	switch strings.ToLower(name) {
	case "utime", "time", "uresolution", "resolution", "uframe", "frame", "ubpm", "bpm", "udelta", "timedelta":
		return true
	default:
		return false
	}
}

// ParseHLSLSchema extracts cbuffer uniform declarations from HLSL source directly into unified ParamSchema.
func ParseHLSLSchema(source string) param.Schema {
	var params []param.Descriptor
	seen := map[string]bool{}

	for _, blk := range cbufferBlockRe.FindAllStringSubmatch(source, -1) {
		lines := strings.Split(blk[1], "\n")
		for _, line := range lines {
			m := cbufferVarRe.FindStringSubmatch(line)
			if len(m) < 4 {
				continue
			}
			hlslType, name, comment := m[1], m[2], m[3]
			if isBuiltinUniform(name) || seen[name] {
				continue
			}
			seen[name] = true

			minV, maxV, defV := 0.0, 1.0, 0.5
			hasRange := false
			if mm := annoMinRe.FindStringSubmatch(comment); len(mm) >= 2 {
				if v, err := strconv.ParseFloat(mm[1], 64); err == nil {
					minV = v
					hasRange = true
				}
			}
			if mm := annoMaxRe.FindStringSubmatch(comment); len(mm) >= 2 {
				if v, err := strconv.ParseFloat(mm[1], 64); err == nil {
					maxV = v
					hasRange = true
				}
			}
			if mm := annoDefRe.FindStringSubmatch(comment); len(mm) >= 2 {
				if v, err := strconv.ParseFloat(mm[1], 64); err == nil {
					defV = v
				}
			} else if hasRange {
				defV = (minV + maxV) * 0.5
			}

			label := strings.TrimPrefix(name, "u")
			if label == "" {
				label = name
			}
			switch hlslType {
			case "bool":
				params = append(params, param.Descriptor{
					ID: name, Name: label, Kind: param.KindBool, Default: param.BoolValue(defV >= 0.5),
				})
			case "int", "uint":
				if !hasRange {
					minV, maxV, defV = 0, 16, 4
				}
				params = append(params, param.Descriptor{
					ID: name, Name: label, Kind: param.KindInt,
					Default: param.IntValue(int64(defV)), Min: param.PtrFloat(minV), Max: param.PtrFloat(maxV), Step: 1,
				})
			case "float4":
				params = append(params, param.Descriptor{
					ID: name, Name: label, Kind: param.KindColor,
					Default: param.ColorValue(0.38, 0.80, 1.0, 1.0),
				})
			default: // float, float2, float3
				params = append(params, param.Descriptor{
					ID: name, Name: label, Kind: param.KindFloat,
					Default: param.FloatValue(defV), Min: param.PtrFloat(minV), Max: param.PtrFloat(maxV), Step: 0.01,
				})
			}
		}
	}
	return param.Schema{Version: 1, Params: params}
}

// ParseISFSchema parses an Interactive Shader Format (ISF) JSON header into unified ParamSchema.
func ParseISFSchema(source string) (ISFMeta, param.Schema, error) {
	m := isfHeaderRe.FindStringSubmatch(source)
	if len(m) < 2 {
		return ISFMeta{}, param.Schema{}, fmt.Errorf("missing ISF /*{ ... }*/ JSON header")
	}
	var doc struct {
		Description string   `json:"DESCRIPTION"`
		Credit      string   `json:"CREDIT"`
		Categories  []string `json:"CATEGORIES"`
		Inputs      []struct {
			Name    string   `json:"NAME"`
			Label   string   `json:"LABEL"`
			Type    string   `json:"TYPE"`
			Default any      `json:"DEFAULT"`
			Min     *float64 `json:"MIN"`
			Max     *float64 `json:"MAX"`
			Labels  []string `json:"LABELS"`
		} `json:"INPUTS"`
	}
	if err := json.Unmarshal([]byte(m[1]), &doc); err != nil {
		return ISFMeta{}, param.Schema{}, fmt.Errorf("parse ISF JSON header: %w", err)
	}
	meta := ISFMeta{
		Description: doc.Description,
		Credit:      doc.Credit,
		Categories:  doc.Categories,
	}
	var params []param.Descriptor
	for _, inp := range doc.Inputs {
		if inp.Name == "" {
			continue
		}
		label := inp.Label
		if label == "" {
			label = inp.Name
		}
		switch strings.ToLower(inp.Type) {
		case "image":
			params = append(params, param.Descriptor{
				ID: inp.Name, Name: label, Kind: param.KindMedia, Default: param.MediaValue(""),
			})
		case "float":
			defVal, _ := param.CoerceJSONValue(param.KindFloat, inp.Default)
			if defVal.Kind == "" {
				defVal = param.FloatValue(0.5)
			}
			minP, maxP := inp.Min, inp.Max
			if minP == nil {
				minP = param.PtrFloat(0)
			}
			if maxP == nil {
				maxP = param.PtrFloat(1)
			}
			params = append(params, param.Descriptor{
				ID: inp.Name, Name: label, Kind: param.KindFloat,
				Default: defVal, Min: minP, Max: maxP, Step: 0.01,
			})
		case "bool":
			defVal, _ := param.CoerceJSONValue(param.KindBool, inp.Default)
			if defVal.Kind == "" {
				defVal = param.BoolValue(false)
			}
			params = append(params, param.Descriptor{
				ID: inp.Name, Name: label, Kind: param.KindBool, Default: defVal,
			})
		case "long":
			if len(inp.Labels) > 0 {
				params = append(params, param.Descriptor{
					ID: inp.Name, Name: label, Kind: param.KindSelect,
					Default: param.SelectValue(inp.Labels[0], 0), Options: inp.Labels,
				})
			} else {
				defVal, _ := param.CoerceJSONValue(param.KindInt, inp.Default)
				if defVal.Kind == "" {
					defVal = param.IntValue(0)
				}
				params = append(params, param.Descriptor{
					ID: inp.Name, Name: label, Kind: param.KindInt, Default: defVal, Min: inp.Min, Max: inp.Max, Step: 1,
				})
			}
		case "color":
			c := param.ColorRGBA{R: 0.38, G: 0.80, B: 1.0, A: 1.0}
			if arr, ok := inp.Default.([]any); ok && len(arr) >= 3 {
				if v, ok := arr[0].(float64); ok {
					c.R = v
				}
				if v, ok := arr[1].(float64); ok {
					c.G = v
				}
				if v, ok := arr[2].(float64); ok {
					c.B = v
				}
				if len(arr) >= 4 {
					if v, ok := arr[3].(float64); ok {
						c.A = v
					}
				}
			}
			params = append(params, param.Descriptor{
				ID: inp.Name, Name: label, Kind: param.KindColor, Default: param.Value{Kind: param.KindColor, Color: c},
			})
		case "event":
			params = append(params, param.Descriptor{
				ID: inp.Name, Name: label, Kind: param.KindTrigger, Default: param.TriggerValue(0),
			})
		}
	}
	return meta, param.Schema{Version: 1, Params: params}, nil
}

// LoadShaderFile reads and compiles/validates an .hlsl, .isf, or .fs shader from disk.
func LoadShaderFile(path string) (*LoadedShader, error) {
	abs, err := filepath.Abs(path)
	if err == nil {
		path = abs
	}
	ext := strings.ToLower(filepath.Ext(path))
	kind := KindHLSL
	if ext == ".isf" || ext == ".fs" {
		kind = KindISF
	}
	ls := &LoadedShader{
		Path: path,
		Name: strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
		Kind: kind,
	}
	if err := ls.Reload(); err != nil {
		return ls, err
	}
	return ls, nil
}

// Reload re-reads the shader from disk, re-extracts its ParamSchema, and compiles HLSL bytecode.
// On syntax error, LastError is populated while preserving the previous valid Bytecode (crash-isolated!).
func (ls *LoadedShader) Reload() error {
	raw, err := os.ReadFile(ls.Path)
	if err != nil {
		ls.mu.Lock()
		ls.LastError = err.Error()
		ls.mu.Unlock()
		return err
	}
	var mod time.Time
	if fi, serr := os.Stat(ls.Path); serr == nil {
		mod = fi.ModTime()
	}
	src := string(raw)

	if ls.Kind == KindISF {
		meta, schema, perr := ParseISFSchema(src)
		ls.mu.Lock()
		defer ls.mu.Unlock()
		ls.Source = src
		ls.ModTime = mod
		if perr != nil {
			ls.LastError = perr.Error()
			return perr
		}
		ls.ISFMeta = meta
		ls.Schema = schema
		ls.LastError = ""
		ls.ReloadCount++
		return nil
	}

	schema := ParseHLSLSchema(src)
	bytecode, cerr := gpu.CompileHLSLPixelShader(src, "PSMain")
	ls.mu.Lock()
	defer ls.mu.Unlock()
	ls.Source = src
	ls.ModTime = mod
	if cerr != nil {
		ls.LastError = cerr.Error()
		return cerr
	}
	ls.Schema = schema
	ls.Bytecode = bytecode
	ls.LastError = ""
	ls.ReloadCount++
	return nil
}

// Snapshot returns thread-safe (schema, lastError, reloadCount).
func (ls *LoadedShader) Snapshot() (param.Schema, string, int) {
	ls.mu.RLock()
	defer ls.mu.RUnlock()
	return ls.Schema, ls.LastError, ls.ReloadCount
}

// Watcher hot-reloads watched .hlsl / .isf / .fs shaders within <100ms on disk save.
type Watcher struct {
	mu       sync.Mutex
	shaders  map[string]*LoadedShader
	onReload func(ls *LoadedShader, err error)
	stopCh   chan struct{}
	running  bool
}

// NewWatcher creates a low-latency (25ms poll) shader hot-reload watcher.
func NewWatcher(onReload func(ls *LoadedShader, err error)) *Watcher {
	return &Watcher{
		shaders:  make(map[string]*LoadedShader),
		onReload: onReload,
	}
}

// Watch registers ls for automatic hot-reload whenever its file changes on disk.
func (w *Watcher) Watch(ls *LoadedShader) {
	if ls == nil || ls.Path == "" {
		return
	}
	w.mu.Lock()
	w.shaders[ls.Path] = ls
	if !w.running {
		w.running = true
		w.stopCh = make(chan struct{})
		go w.loop(w.stopCh)
	}
	w.mu.Unlock()
}

// Stop stops the shader hot-reload watcher cleanly.
func (w *Watcher) Stop() {
	w.mu.Lock()
	if w.running {
		w.running = false
		close(w.stopCh)
	}
	w.mu.Unlock()
}

func (w *Watcher) loop(stopCh chan struct{}) {
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			w.mu.Lock()
			list := make([]*LoadedShader, 0, len(w.shaders))
			for _, s := range w.shaders {
				list = append(list, s)
			}
			cb := w.onReload
			w.mu.Unlock()

			for _, ls := range list {
				fi, err := os.Stat(ls.Path)
				if err != nil {
					continue
				}
				ls.mu.RLock()
				prev := ls.ModTime
				ls.mu.RUnlock()
				if fi.ModTime().After(prev) {
					rerr := ls.Reload()
					if cb != nil {
						cb(ls, rerr)
					}
				}
			}
		}
	}
}
