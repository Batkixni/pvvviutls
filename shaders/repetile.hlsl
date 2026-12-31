cbuffer Params : register(b0) {
    float uTime;
    float uRepeatX; // @min 1 @max 16 @default 3
    float uRepeatY; // @min 1 @max 16 @default 3
    bool uMirror;   // @default 1
};
Texture2D uTex : register(t0);
SamplerState uSamp : register(s0);

float4 PSMain(float4 pos : SV_POSITION, float2 uv : TEXCOORD0) : SV_TARGET {
    float2 t = uv * float2(max(1.0, uRepeatX), max(1.0, uRepeatY));
    float2 f = frac(t);
    if (uMirror) {
        float2 fl = floor(t);
        if (fmod(fl.x, 2.0) >= 1.0) f.x = 1.0 - f.x;
        if (fmod(fl.y, 2.0) >= 1.0) f.y = 1.0 - f.y;
    }
    return uTex.Sample(uSamp, f);
}
