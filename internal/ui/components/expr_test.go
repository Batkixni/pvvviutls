package components

import (
	"math"
	"testing"
)

func TestEvalMathExpression(t *testing.T) {
	cases := []struct {
		expr string
		want float64
	}{
		{"42", 42},
		{"1920/2", 960},
		{"10 + 20 * 3", 70},
		{"(10 + 20) * 3", 90},
		{"-0.5 + 1.25", 0.75},
		{"360 / (4 + 2)", 60},
	}
	for _, tc := range cases {
		got, err := EvalMathExpression(tc.expr)
		if err != nil {
			t.Fatalf("EvalMathExpression(%q) unexpected error: %v", tc.expr, err)
		}
		if math.Abs(got-tc.want) > 1e-6 {
			t.Fatalf("EvalMathExpression(%q) = %v, want %v", tc.expr, got, tc.want)
		}
	}

	if _, err := EvalMathExpression("10/0"); err == nil {
		t.Fatalf("expected error on division by zero")
	}
}

func TestFuzzyMatch(t *testing.T) {
	if !FuzzyMatch("Plugin aexlo Glow.aex", "aexg") {
		t.Fatalf("expected fuzzy match to succeed")
	}
	if FuzzyMatch("Solid Color", "xyz") {
		t.Fatalf("expected fuzzy match to fail")
	}
}
