cbuffer Params : register(b0) {
    float uTime;
    float uSegments; // @min 2 @max 16 @default 6
    float uSpin;     // @min -360 @max 360 @default 0
};
Texture2D uTex : register(t0);
SamplerState uSamp : register(s0);

float4 PSMain(float4 pos : SV_POSITION, float2 uv : TEXCOORD0) : SV_TARGET {
    float2 p = uv - 0.5;
    float r = length(p);
    float a = atan2(p.y, p.x) + radians(uSpin);
    float seg = 6.2831853 / max(2.0, uSegments);
    a = abs(fmod(abs(a), seg) - seg * 0.5);
    float2 kuv = float2(cos(a), sin(a)) * r + 0.5;
    return uTex.Sample(uSamp, saturate(kuv));
}
