cbuffer Params : register(b0) {
    float uTime;
    float uRings;     // @min 1 @max 12 @default 5
    float uThickness; // @min 0.005 @max 0.1 @default 0.02
    float4 uAccent;
};
Texture2D uTex : register(t0);
SamplerState uSamp : register(s0);

float4 PSMain(float4 pos : SV_POSITION, float2 uv : TEXCOORD0) : SV_TARGET {
    float4 base = uTex.Sample(uSamp, uv);
    float d = length(uv - 0.5);
    float wave = abs(frac(d * uRings - uTime * 0.6) - 0.5);
    float glow = smoothstep(uThickness, 0.0, wave);
    return float4(saturate(base.rgb + uAccent.rgb * glow), max(base.a, glow));
}
