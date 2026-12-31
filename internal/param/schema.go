package param

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Kind defines the unified parameter type shared across Comp ExposedParams,
// pvv-web.json, HLSL/ISF Shaders, fx-helpers / ec-helper plugins, Inspector,
// Keyframes, goja expressions, Web Control Surface, and MCP.
type Kind string

const (
	KindString  Kind = "string"
	KindFloat   Kind = "float"
	KindInt     Kind = "int"
	KindBool    Kind = "bool"
	KindColor   Kind = "color"
	KindSelect  Kind = "select"
	KindMedia   Kind = "media"
	KindTrigger Kind = "trigger"
)

// Valid reports whether k is one of the 8 canonical unified ParamSchema kinds.
func (k Kind) Valid() bool {
	switch k {
	case KindString, KindFloat, KindInt, KindBool, KindColor, KindSelect, KindMedia, KindTrigger:
		return true
	default:
		return false
	}
}

// ColorRGBA represents a normalized 0..1 RGBA color.
type ColorRGBA struct {
	R float64 `json:"r"`
	G float64 `json:"g"`
	B float64 `json:"b"`
	A float64 `json:"a"`
}

// Hex formats the RGB components as #RRGGBB (or #RRGGBBAA when alpha < 1).
func (c ColorRGBA) Hex() string {
	cl := func(v float64) int {
		if v < 0 {
			return 0
		}
		if v > 1 {
			return 255
		}
		return int(math.Round(v * 255))
	}
	if c.A < 0.999 {
		return fmt.Sprintf("#%02X%02X%02X%02X", cl(c.R), cl(c.G), cl(c.B), cl(c.A))
	}
	return fmt.Sprintf("#%02X%02X%02X", cl(c.R), cl(c.G), cl(c.B))
}

// ParseHexColor parses #RGB, #RRGGBB, or #RRGGBBAA into a normalized ColorRGBA.
func ParseHexColor(s string) (ColorRGBA, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	switch len(s) {
	case 3:
		r, err1 := strconv.ParseUint(string([]byte{s[0], s[0]}), 16, 8)
		g, err2 := strconv.ParseUint(string([]byte{s[1], s[1]}), 16, 8)
		b, err3 := strconv.ParseUint(string([]byte{s[2], s[2]}), 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return ColorRGBA{}, fmt.Errorf("invalid hex color %q", s)
		}
		return ColorRGBA{R: float64(r) / 255, G: float64(g) / 255, B: float64(b) / 255, A: 1}, nil
	case 6:
		r, err1 := strconv.ParseUint(s[0:2], 16, 8)
		g, err2 := strconv.ParseUint(s[2:4], 16, 8)
		b, err3 := strconv.ParseUint(s[4:6], 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return ColorRGBA{}, fmt.Errorf("invalid hex color %q", s)
		}
		return ColorRGBA{R: float64(r) / 255, G: float64(g) / 255, B: float64(b) / 255, A: 1}, nil
	case 8:
		r, err1 := strconv.ParseUint(s[0:2], 16, 8)
		g, err2 := strconv.ParseUint(s[2:4], 16, 8)
		b, err3 := strconv.ParseUint(s[4:6], 16, 8)
		a, err4 := strconv.ParseUint(s[6:8], 16, 8)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			return ColorRGBA{}, fmt.Errorf("invalid hex color %q", s)
		}
		return ColorRGBA{R: float64(r) / 255, G: float64(g) / 255, B: float64(b) / 255, A: float64(a) / 255}, nil
	default:
		return ColorRGBA{}, fmt.Errorf("invalid hex color %q", s)
	}
}

// Value holds a single strongly-typed parameter value across all 8 unified kinds.
type Value struct {
	Kind    Kind      `json:"kind"`
	Float   float64   `json:"float,omitempty"`
	Int     int64     `json:"int,omitempty"`
	Bool    bool      `json:"bool,omitempty"`
	String  string    `json:"string,omitempty"`
	Color   ColorRGBA `json:"color,omitempty"`
	Media   string    `json:"media,omitempty"`   // MediaAsset ID, file path, or TOP source binding
	Trigger uint64    `json:"trigger,omitempty"` // Monotonic trigger pulse counter
}

func FloatValue(v float64) Value           { return Value{Kind: KindFloat, Float: v} }
func IntValue(v int64) Value               { return Value{Kind: KindInt, Int: v} }
func BoolValue(v bool) Value               { return Value{Kind: KindBool, Bool: v} }
func StringValue(v string) Value           { return Value{Kind: KindString, String: v} }
func SelectValue(v string, idx int) Value  { return Value{Kind: KindSelect, String: v, Int: int64(idx)} }
func ColorValue(r, g, b, a float64) Value  { return Value{Kind: KindColor, Color: ColorRGBA{R: r, G: g, B: b, A: a}} }
func MediaValue(ref string) Value          { return Value{Kind: KindMedia, Media: ref} }
func TriggerValue(seq uint64) Value        { return Value{Kind: KindTrigger, Trigger: seq} }

// AsFloat coerces any numeric/bool/select/trigger Value into a float64 for expressions & keyframes.
func (v Value) AsFloat() float64 {
	switch v.Kind {
	case KindFloat:
		return v.Float
	case KindInt, KindSelect:
		return float64(v.Int)
	case KindBool:
		if v.Bool {
			return 1
		}
		return 0
	case KindTrigger:
		return float64(v.Trigger)
	case KindColor:
		return v.Color.R
	default:
		if f, err := strconv.ParseFloat(strings.TrimSpace(v.String), 64); err == nil {
			return f
		}
		return v.Float
	}
}

// AsString formats any Value as a human- or script-readable string.
func (v Value) AsString() string {
	switch v.Kind {
	case KindString, KindSelect:
		return v.String
	case KindMedia:
		return v.Media
	case KindColor:
		return v.Color.Hex()
	case KindBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case KindInt:
		return strconv.FormatInt(v.Int, 10)
	case KindTrigger:
		return strconv.FormatUint(v.Trigger, 10)
	default:
		return strconv.FormatFloat(v.Float, 'f', -1, 64)
	}
}

// Descriptor defines a single parameter in a ParamSchema.
type Descriptor struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Kind        Kind     `json:"type"`
	Group       string   `json:"group,omitempty"`
	Unit        string   `json:"unit,omitempty"`
	Description string   `json:"description,omitempty"`
	Default     Value    `json:"default"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	Step        float64  `json:"step,omitempty"`
	Options     []string `json:"options,omitempty"`
}

// Clamp enforces Descriptor bounds and option validity on v.
func (d Descriptor) Clamp(v Value) Value {
	v.Kind = d.Kind
	switch d.Kind {
	case KindFloat:
		if math.IsNaN(v.Float) || math.IsInf(v.Float, 0) {
			v.Float = d.Default.Float
		}
		if d.Min != nil && v.Float < *d.Min {
			v.Float = *d.Min
		}
		if d.Max != nil && v.Float > *d.Max {
			v.Float = *d.Max
		}
	case KindInt:
		if d.Min != nil && float64(v.Int) < *d.Min {
			v.Int = int64(math.Round(*d.Min))
		}
		if d.Max != nil && float64(v.Int) > *d.Max {
			v.Int = int64(math.Round(*d.Max))
		}
	case KindSelect:
		if len(d.Options) > 0 {
			if v.String != "" {
				found := -1
				for i, opt := range d.Options {
					if opt == v.String {
						found = i
						break
					}
				}
				if found >= 0 {
					v.Int = int64(found)
				} else {
					idx := int(v.Int)
					if idx < 0 || idx >= len(d.Options) {
						idx = 0
					}
					v.Int = int64(idx)
					v.String = d.Options[idx]
				}
			} else {
				idx := int(v.Int)
				if idx < 0 || idx >= len(d.Options) {
					idx = 0
				}
				v.Int = int64(idx)
				v.String = d.Options[idx]
			}
		}
	case KindColor:
		clamp01 := func(x float64) float64 {
			if x < 0 || math.IsNaN(x) {
				return 0
			}
			if x > 1 {
				return 1
			}
			return x
		}
		v.Color.R = clamp01(v.Color.R)
		v.Color.G = clamp01(v.Color.G)
		v.Color.B = clamp01(v.Color.B)
		v.Color.A = clamp01(v.Color.A)
	}
	return v
}

// Schema is an ordered collection of unified parameter descriptors.
type Schema struct {
	Version int          `json:"version,omitempty"`
	Params  []Descriptor `json:"params"`
}

// Validate verifies all descriptors have unique IDs, valid Kinds, and sensible bounds.
func (s Schema) Validate() error {
	seen := make(map[string]bool, len(s.Params))
	for i, d := range s.Params {
		if strings.TrimSpace(d.ID) == "" {
			return fmt.Errorf("param[%d]: empty id", i)
		}
		if seen[d.ID] {
			return fmt.Errorf("param %q: duplicate id", d.ID)
		}
		seen[d.ID] = true
		if !d.Kind.Valid() {
			return fmt.Errorf("param %q: unsupported kind %q", d.ID, d.Kind)
		}
		if d.Min != nil && d.Max != nil && *d.Min > *d.Max {
			return fmt.Errorf("param %q: min (%v) > max (%v)", d.ID, *d.Min, *d.Max)
		}
		if d.Kind == KindSelect && len(d.Options) == 0 {
			return fmt.Errorf("param %q: select kind requires options", d.ID)
		}
	}
	return nil
}

// Find returns a pointer to the descriptor with matching ID, or nil.
func (s *Schema) Find(id string) *Descriptor {
	if s == nil {
		return nil
	}
	for i := range s.Params {
		if s.Params[i].ID == id {
			return &s.Params[i]
		}
	}
	return nil
}

// Defaults returns a fresh map of parameter ID -> default clamped Value.
func (s Schema) Defaults() map[string]Value {
	out := make(map[string]Value, len(s.Params))
	for _, d := range s.Params {
		v := d.Default
		if v.Kind == "" {
			v.Kind = d.Kind
		}
		out[d.ID] = d.Clamp(v)
	}
	return out
}

// MergeOverrides applies override values onto schema defaults, enforcing descriptor constraints.
func (s Schema) MergeOverrides(overrides map[string]Value) map[string]Value {
	out := s.Defaults()
	for id, ov := range overrides {
		if d := s.Find(id); d != nil {
			out[id] = d.Clamp(ov)
		}
	}
	return out
}

// CoerceJSONValue converts a loose JSON value (e.g. from pvv-web.json, HTTP control, or MCP)
// into a strongly-typed Value matching kind.
func CoerceJSONValue(kind Kind, raw any) (Value, error) {
	if v, ok := raw.(Value); ok {
		v.Kind = kind
		return v, nil
	}
	switch kind {
	case KindFloat:
		f, err := toFloat64(raw)
		if err != nil {
			return Value{}, err
		}
		return FloatValue(f), nil
	case KindInt:
		f, err := toFloat64(raw)
		if err != nil {
			return Value{}, err
		}
		return IntValue(int64(math.Round(f))), nil
	case KindBool:
		switch b := raw.(type) {
		case bool:
			return BoolValue(b), nil
		case float64:
			return BoolValue(b >= 0.5), nil
		case int:
			return BoolValue(b != 0), nil
		case string:
			return BoolValue(strings.EqualFold(b, "true") || b == "1"), nil
		default:
			return Value{}, fmt.Errorf("cannot coerce %T to bool", raw)
		}
	case KindString:
		return StringValue(fmt.Sprint(raw)), nil
	case KindMedia:
		return MediaValue(fmt.Sprint(raw)), nil
	case KindSelect:
		switch x := raw.(type) {
		case string:
			return SelectValue(x, 0), nil
		case float64:
			return SelectValue("", int(math.Round(x))), nil
		case int:
			return SelectValue("", x), nil
		default:
			return SelectValue(fmt.Sprint(raw), 0), nil
		}
	case KindTrigger:
		f, err := toFloat64(raw)
		if err != nil {
			return TriggerValue(1), nil
		}
		if f < 0 {
			f = 0
		}
		return TriggerValue(uint64(math.Round(f))), nil
	case KindColor:
		switch x := raw.(type) {
		case string:
			c, err := ParseHexColor(x)
			if err != nil {
				return Value{}, err
			}
			return Value{Kind: KindColor, Color: c}, nil
		case map[string]any:
			b, err := json.Marshal(x)
			if err != nil {
				return Value{}, err
			}
			var c ColorRGBA
			if err := json.Unmarshal(b, &c); err != nil {
				return Value{}, err
			}
			if c.A == 0 {
				if _, hasA := x["a"]; !hasA {
					c.A = 1
				}
			}
			return Value{Kind: KindColor, Color: c}, nil
		default:
			return Value{}, fmt.Errorf("cannot coerce %T to color", raw)
		}
	default:
		return Value{}, fmt.Errorf("unknown param kind %q", kind)
	}
}

func toFloat64(raw any) (float64, error) {
	switch x := raw.(type) {
	case float64:
		return x, nil
	case float32:
		return float64(x), nil
	case int:
		return float64(x), nil
	case int64:
		return float64(x), nil
	case uint64:
		return float64(x), nil
	case json.Number:
		return x.Float64()
	case string:
		return strconv.ParseFloat(strings.TrimSpace(x), 64)
	default:
		return 0, fmt.Errorf("cannot coerce %T to float64", raw)
	}
}

// PtrFloat returns a heap pointer to v for convenient Descriptor Min/Max construction.
func PtrFloat(v float64) *float64 { return &v }
