//go:build windows

package gpu

import (
	"testing"
)

const sampleHLSL = `
cbuffer Params : register(b0) {
    float uTime;
    float uIntensity;
    float2 uResolution;
};
Texture2D uTex : register(t0);
SamplerState uSamp : register(s0);

float4 PSMain(float4 pos : SV_POSITION, float2 uv : TEXCOORD0) : SV_TARGET {
    float4 c = uTex.Sample(uSamp, uv);
    float pulse = 0.5 + 0.5 * sin(uTime * 3.14159 + uv.x * 6.28318);
    return float4(c.rgb * (1.0 + pulse * uIntensity), c.a);
}
`

// TestD3D11Lifecycle50CyclesZeroLeak satisfies Phase 6's mandatory leak-detector check:
// open/create D3D11 Device + Shared Texture2D + compiled HLSL PixelShader + Release 50 times,
// verifying ActiveObjectCount returns strictly to 0 with zero VRAM/COM leaks.
func TestD3D11Lifecycle50CyclesZeroLeak(t *testing.T) {
	baseCount := ActiveObjectCount()

	for cycle := 0; cycle < 50; cycle++ {
		dev, err := NewDevice()
		if err != nil {
			t.Fatalf("cycle %d: NewDevice failed: %v", cycle, err)
		}
		tex, err := dev.CreateTexture2D(256, 256, true)
		if err != nil {
			dev.Release()
			t.Fatalf("cycle %d: CreateTexture2D failed: %v", cycle, err)
		}
		ps, err := dev.CreatePixelShader(sampleHLSL, "PSMain")
		if err != nil {
			tex.Release()
			dev.Release()
			t.Fatalf("cycle %d: CreatePixelShader failed: %v", cycle, err)
		}
		ps.Release()
		tex.Release()
		dev.Release()
	}

	if got := ActiveObjectCount(); got != baseCount {
		t.Fatalf("D3D11 COM Leak Detected after 50 cycles: active=%d want=%d", got, baseCount)
	}
}

func TestHLSLSyntaxErrorIsolatedCleanly(t *testing.T) {
	base := ActiveObjectCount()
	_, err := CompileHLSLPixelShader(`float4 PSMain() : SV_TARGET { THIS_IS_BROKEN_HLSL; }`, "PSMain")
	if err == nil {
		t.Fatalf("expected HLSL compile error for broken shader")
	}
	if ActiveObjectCount() != base {
		t.Fatalf("error blob leaked COM reference: active=%d want=%d", ActiveObjectCount(), base)
	}
}
