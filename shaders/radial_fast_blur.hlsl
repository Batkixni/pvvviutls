cbuffer Params : register(b0) {
    float uTime;
    float uAmount; // @min 0 @max 0.5 @default 0.12
    int uSamples;  // @min 4 @max 24 @default 12
};
Texture2D uTex : register(t0);
SamplerState uSamp : register(s0);

float4 PSMain(float4 pos : SV_POSITION, float2 uv : TEXCOORD0) : SV_TARGET {
    float2 center = float2(0.5, 0.5);
    float2 delta = (uv - center) * uAmount;
    int n = clamp(uSamples, 4, 24);
    float4 acc = float4(0, 0, 0, 0);
    [loop]
    for (int i = 0; i < n; i++) {
        float t = (float)i / (float)n;
        acc += uTex.Sample(uSamp, uv - delta * t);
    }
    return acc / (float)n;
}
