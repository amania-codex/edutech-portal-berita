package nlp

import (
	"math"
	"testing"
)

func TestWeightedQuantile(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	// bobot sama → median biasa
	if m := WeightedQuantile([]float64{30, 10, 20}, []float64{1, 1, 1}, 0.5); !near(m, 20) {
		t.Fatalf("median = %v", m)
	}
	if m := WeightedQuantile([]float64{10, 20, 30, 40}, []float64{1, 1, 1, 1}, 0.5); !near(m, 25) {
		t.Fatalf("median genap = %v", m)
	}
	// bobot besar menarik median ke arah datanya
	if m := WeightedQuantile([]float64{10, 100}, []float64{9, 1}, 0.5); m >= 55 {
		t.Fatalf("median berbobot = %v, harus dekat 10", m)
	}
	// ujung & data tunggal & bobot nol
	if m := WeightedQuantile([]float64{5, 7}, []float64{1, 1}, 0); !near(m, 5) {
		t.Fatalf("q0 = %v", m)
	}
	if m := WeightedQuantile([]float64{5, 7}, []float64{1, 1}, 1); !near(m, 7) {
		t.Fatalf("q1 = %v", m)
	}
	if m := WeightedQuantile([]float64{42}, []float64{3}, 0.25); !near(m, 42) {
		t.Fatalf("tunggal = %v", m)
	}
	if m := WeightedQuantile([]float64{1, 2}, []float64{0, 0}, 0.5); m != 0 {
		t.Fatalf("tanpa bobot = %v", m)
	}
}
