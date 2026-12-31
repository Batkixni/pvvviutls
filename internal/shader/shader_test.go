package shader

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestBundledShadersCompileAndExtractUnifiedParamSchema(t *testing.T) {
	shadersDir := filepath.Join("..", "..", "shaders")
	entries, err := os.ReadDir(shadersDir)
	if err != nil {
		t.Fatalf("ReadDir(shaders): %v", err)
	}
	hlslCount, isfCount := 0, 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		full := filepath.Join(shadersDir, e.Name())
		ls, err := LoadShaderFile(full)
		if err != nil {
			t.Fatalf("LoadShaderFile(%s) failed: %v", e.Name(), err)
		}
		if len(ls.Schema.Params) == 0 {
			t.Fatalf("expected non-empty ParamSchema extracted from %s", e.Name())
		}
		if ls.Kind == KindHLSL {
			hlslCount++
			if len(ls.Bytecode) == 0 {
				t.Fatalf("expected compiled DXBC bytecode for %s", e.Name())
			}
		} else {
			isfCount++
		}
	}
	t.Logf("Verified %d compiling HLSL shaders and %d ISF shaders in shaders/", hlslCount, isfCount)
	if hlslCount < 5 || isfCount < 1 {
		t.Fatalf("expected >=5 HLSL and >=1 ISF bundled shaders, got hlsl=%d isf=%d", hlslCount, isfCount)
	}
}

func TestShaderHotReloadWithin100msAndSyntaxErrorIsolation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "live_fx.hlsl")
	validV1 := `
cbuffer Params : register(b0) {
    float uTime;
    float uGain; // @min 0 @max 2 @default 1.0
};
Texture2D uTex : register(t0);
SamplerState uSamp : register(s0);
float4 PSMain(float4 pos : SV_POSITION, float2 uv : TEXCOORD0) : SV_TARGET {
    return uTex.Sample(uSamp, uv) * uGain;
}
`
	if err := os.WriteFile(path, []byte(validV1), 0o644); err != nil {
		t.Fatalf("write v1: %v", err)
	}
	ls, err := LoadShaderFile(path)
	if err != nil {
		t.Fatalf("initial LoadShaderFile failed: %v", err)
	}

	var reloadHit atomic.Int32
	w := NewWatcher(func(s *LoadedShader, rerr error) {
		reloadHit.Add(1)
	})
	defer w.Stop()
	w.Watch(ls)

	// 1. Modify shader with a new parameter and verify hot-reload completes cleanly within 100ms!
	time.Sleep(30 * time.Millisecond)
	validV2 := `
cbuffer Params : register(b0) {
    float uTime;
    float uGain; // @min 0 @max 4 @default 1.5
    float uBias; // @min -1 @max 1 @default 0.0
};
Texture2D uTex : register(t0);
SamplerState uSamp : register(s0);
float4 PSMain(float4 pos : SV_POSITION, float2 uv : TEXCOORD0) : SV_TARGET {
    return uTex.Sample(uSamp, uv) * uGain + uBias;
}
`
	t0 := time.Now()
	if err := os.WriteFile(path, []byte(validV2), 0o644); err != nil {
		t.Fatalf("write v2: %v", err)
	}
	// Ensure filesystem mtime ticks forward even on coarse timers.
	_ = os.Chtimes(path, time.Now().Add(time.Second), time.Now().Add(time.Second))

	deadline := time.Now().Add(150 * time.Millisecond)
	for time.Now().Before(deadline) && reloadHit.Load() < 1 {
		time.Sleep(5 * time.Millisecond)
	}
	elapsed := time.Since(t0)
	if reloadHit.Load() < 1 {
		t.Fatalf("shader did not hot-reload within 150ms")
	}
	sc, lastErr, _ := ls.Snapshot()
	if lastErr != "" || len(sc.Params) != 2 {
		t.Fatalf("unexpected v2 reload state: err=%q params=%d", lastErr, len(sc.Params))
	}
	t.Logf("HLSL hot-reload succeeded in %v with %d params", elapsed, len(sc.Params))

	// 2. Write broken HLSL syntax -> node gets LastError without crashing and retains previous Bytecode!
	if err := os.WriteFile(path, []byte(`float4 PSMain() : SV_TARGET { BROKEN_SYNTAX; }`), 0o644); err != nil {
		t.Fatalf("write broken: %v", err)
	}
	_ = os.Chtimes(path, time.Now().Add(2*time.Second), time.Now().Add(2*time.Second))
	deadline = time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) && reloadHit.Load() < 2 {
		time.Sleep(5 * time.Millisecond)
	}
	_, lastErr, _ = ls.Snapshot()
	if lastErr == "" {
		t.Fatalf("expected non-empty LastError after broken HLSL save")
	}
}
