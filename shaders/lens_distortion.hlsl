cbuffer Params : register(b0) {
    float uTime;
    float uDistortion; // @min -1 @max 1 @default 0.25
    float uChromatic;  // @min 0 @max 0.05 @default 0.008
};
Texture2D uTex : register(t0);
SamplerState uSamp : register(s0);

float4 PSMain(float4 pos : SV_POSITION, float2 uv : TEXCOORD0) : SV_TARGET {
    float2 p = uv - 0.5;
    float r2 = dot(p, p);
    float2 uvR = 0.5 + p * (1.0 + (uDistortion + uChromatic) * r2);
    float2 uvG = 0.5 + p * (1.0 + uDistortion * r2);
    float2 uvB = 0.5 + p * (1.0 + (uDistortion - uChromatic) * r2);
    float r = uTex.Sample(uSamp, saturate(uvR)).r;
    float4 g = uTex.Sample(uSamp, saturate(uvG));
    float b = uTex.Sample(uSamp, saturate(uvB)).b;
    return float4(r, g.g, b, g.a);
}
