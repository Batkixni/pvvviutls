cbuffer Params : register(b0) {
    float uTime;
    float uAngle;     // @min -180 @max 180 @default 35
    float uWidth;     // @min 0.02 @max 0.6 @default 0.14
    float uIntensity; // @min 0 @max 3 @default 1.2
    float4 uSweepColor;
};
Texture2D uTex : register(t0);
SamplerState uSamp : register(s0);

float4 PSMain(float4 pos : SV_POSITION, float2 uv : TEXCOORD0) : SV_TARGET {
    float4 base = uTex.Sample(uSamp, uv);
    float rad = radians(uAngle);
    float2 dir = float2(cos(rad), sin(rad));
    float sweepPos = frac(uTime * 0.45) * 2.4 - 0.7;
    float dist = abs(dot(uv - 0.5, dir) - sweepPos);
    float band = smoothstep(uWidth, 0.0, dist) * uIntensity;
    return float4(base.rgb + uSweepColor.rgb * band * base.a, base.a);
}
