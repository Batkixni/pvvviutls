package param

import (
	"encoding/json"
	"math"
	"testing"
)

func TestParamSchemaAllTypesAndSerialization(t *testing.T) {
	schema := Schema{
		Version: 1,
		Params: []Descriptor{
			{ID: "title", Name: "Player Name", Kind: KindString, Default: StringValue("GUEST")},
			{ID: "gain", Name: "Gain", Kind: KindFloat, Default: FloatValue(0.8), Min: PtrFloat(0), Max: PtrFloat(2), Step: 0.05},
			{ID: "score", Name: "Score", Kind: KindInt, Default: IntValue(0), Min: PtrFloat(0), Max: PtrFloat(99)},
			{ID: "active", Name: "Active", Kind: KindBool, Default: BoolValue(true)},
			{ID: "accent", Name: "Team Color", Kind: KindColor, Default: ColorValue(0.2, 0.6, 1.0, 1.0)},
			{ID: "layout", Name: "Layout", Kind: KindSelect, Default: SelectValue("Wide", 1), Options: []string{"Compact", "Wide", "Full"}},
			{ID: "cam", Name: "Camera Feed", Kind: KindMedia, Default: MediaValue("cam-1")},
			{ID: "take", Name: "Take Cue", Kind: KindTrigger, Default: TriggerValue(0)},
		},
	}
	if err := schema.Validate(); err != nil {
		t.Fatalf("schema.Validate failed: %v", err)
	}

	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var decoded Schema
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if err := decoded.Validate(); err != nil {
		t.Fatalf("decoded.Validate failed: %v", err)
	}
	if len(decoded.Params) != 8 {
		t.Fatalf("expected 8 params, got %d", len(decoded.Params))
	}

	merged := decoded.MergeOverrides(map[string]Value{
		"gain":   FloatValue(5.0), // clamped to 2.0
		"score":  IntValue(-4),    // clamped to 0
		"layout": SelectValue("Full", 0),
		"accent": ColorValue(1.5, -0.2, 0.5, 1.0),
		"take":   TriggerValue(3),
	})
	if merged["gain"].Float != 2.0 {
		t.Fatalf("expected gain clamped to 2.0, got %v", merged["gain"].Float)
	}
	if merged["score"].Int != 0 {
		t.Fatalf("expected score clamped to 0, got %v", merged["score"].Int)
	}
	if merged["layout"].String != "Full" || merged["layout"].Int != 2 {
		t.Fatalf("unexpected select resolution: %+v", merged["layout"])
	}
	if merged["accent"].Color.R != 1.0 || merged["accent"].Color.G != 0.0 {
		t.Fatalf("color not clamped: %+v", merged["accent"].Color)
	}
	if merged["take"].Trigger != 3 {
		t.Fatalf("trigger not preserved: %+v", merged["take"])
	}
}

func TestCoerceJSONValue(t *testing.T) {
	c, err := CoerceJSONValue(KindColor, "#60CDFF")
	if err != nil {
		t.Fatalf("CoerceJSONValue hex color failed: %v", err)
	}
	if math.Abs(c.Color.R-float64(0x60)/255.0) > 1e-3 || c.Color.Hex() != "#60CDFF" {
		t.Fatalf("unexpected hex color: %+v (%s)", c.Color, c.Color.Hex())
	}

	b, err := CoerceJSONValue(KindBool, "true")
	if err != nil || !b.Bool {
		t.Fatalf("CoerceJSONValue bool failed: %+v %v", b, err)
	}

	i, err := CoerceJSONValue(KindInt, 42.6)
	if err != nil || i.Int != 43 {
		t.Fatalf("CoerceJSONValue int failed: %+v %v", i, err)
	}
}
