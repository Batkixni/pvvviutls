package engine

import "math"

// EvalParam deterministically evaluates a ParamSpec at a local frame.
func EvalParam(p *ParamSpec, localFrame int) float64 {
	if p == nil {
		return 0
	}
	n := len(p.Keyframes)
	if n == 0 {
		return p.Value
	}
	if localFrame <= p.Keyframes[0].Frame {
		return p.Keyframes[0].Value
	}
	if localFrame >= p.Keyframes[n-1].Frame {
		return p.Keyframes[n-1].Value
	}

	for i := 0; i < n-1; i++ {
		k0 := p.Keyframes[i]
		k1 := p.Keyframes[i+1]
		if localFrame >= k0.Frame && localFrame <= k1.Frame {
			span := float64(k1.Frame - k0.Frame)
			if span <= 0 {
				return k1.Value
			}
			t := float64(localFrame-k0.Frame) / span
			eased := EvalEasing(t, k0.Easing, k0.Bezier)
			return k0.Value + (k1.Value-k0.Value)*eased
		}
	}
	return p.Value
}

// EvalEasing maps linear progress t in [0, 1] through an easing curve.
func EvalEasing(t float64, kind EasingType, bezier CubicBezier) float64 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	switch kind {
	case EasingLinear, "":
		return t
	case EasingHold:
		return 0
	case EasingEaseIn:
		return solveCubicBezier(t, 0.42, 0, 1, 1)
	case EasingEaseOut:
		return solveCubicBezier(t, 0, 0, 0.58, 1)
	case EasingEaseInOut:
		return solveCubicBezier(t, 0.42, 0, 0.58, 1)
	case EasingBezier:
		return solveCubicBezier(t, bezier.X1, bezier.Y1, bezier.X2, bezier.Y2)
	default:
		return t
	}
}

func sampleCurve(a, b, c, t float64) float64 {
	return ((a*t+b)*t + c) * t
}

func sampleCurveDerivative(a, b, c, t float64) float64 {
	return (3*a*t+2*b)*t + c
}

// solveCubicBezier computes y(x) for a cubic bezier with endpoints (0,0) and (1,1).
func solveCubicBezier(x, x1, y1, x2, y2 float64) float64 {
	cx := 3 * x1
	bx := 3*(x2-x1) - cx
	ax := 1 - cx - bx

	cy := 3 * y1
	by := 3*(y2-y1) - cy
	ay := 1 - cy - by

	// Newton-Raphson solver for t given x.
	t := x
	for i := 0; i < 6; i++ {
		errX := sampleCurve(ax, bx, cx, t) - x
		if math.Abs(errX) < 1e-6 {
			return sampleCurve(ay, by, cy, t)
		}
		d := sampleCurveDerivative(ax, bx, cx, t)
		if math.Abs(d) < 1e-6 {
			break
		}
		t -= errX / d
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
	}

	// Bisection fallback for steep curves.
	lo, hi := 0.0, 1.0
	t = x
	for i := 0; i < 16; i++ {
		cur := sampleCurve(ax, bx, cx, t)
		if math.Abs(cur-x) < 1e-6 {
			break
		}
		if cur < x {
			lo = t
		} else {
			hi = t
		}
		t = (lo + hi) * 0.5
	}
	return sampleCurve(ay, by, cy, t)
}
