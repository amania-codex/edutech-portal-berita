package nlp

import (
	"math"
	"math/rand"
)

// ---------- Thompson Sampling (multi-armed bandit) untuk urutan poster ----------
//
// Setiap poster dianggap "lengan" dengan peluang diklik (CTR) yang belum diketahui.
// Keyakinan tentang CTR poster = distribusi Beta(α₀ + klik, β₀ + tayang − klik).
// Setiap kali halaman dibuat, satu angka diambil acak dari distribusi tiap poster dan poster
// diurutkan dari angka terbesar. Poster yang terbukti sering diklik lebih sering tampil di posisi
// pertama (eksploitasi), tetapi poster baru yang datanya masih sedikit tetap mendapat giliran
// karena distribusinya masih lebar (eksplorasi).
//
// Prior (α₀, β₀) memakai empirical Bayes: rata-rata CTR semua poster dengan kekuatan setara
// 50 tayangan. Tanpa ini, poster baru (Beta(1,1) = CTR 0–100% merata) akan hampir selalu
// menang melawan poster lama yang CTR-nya wajar beberapa persen.

// Arm — data satu poster.
type Arm struct {
	ID     uint
	Views  int64
	Clicks int64
}

// Prior — distribusi awal Beta(A, B) untuk poster yang belum punya data.
type Prior struct{ A, B float64 }

const priorStrength = 50

// EmpiricalPrior menghitung prior dari rata-rata CTR seluruh poster.
func EmpiricalPrior(arms []Arm) Prior {
	var views, clicks int64
	for _, a := range arms {
		if a.Views > 0 {
			views += a.Views
			clicks += min(a.Clicks, a.Views)
		}
	}
	mean := (float64(clicks) + 1) / (float64(views) + 2)
	return Prior{mean * priorStrength, (1 - mean) * priorStrength}
}

func (a Arm) params(p Prior) (float64, float64) {
	clicks := min(max(a.Clicks, 0), max(a.Views, 0))
	return p.A + float64(clicks), p.B + float64(max(a.Views, 0)-clicks)
}

// MeanCTR — perkiraan CTR (rata-rata distribusi Beta).
func (a Arm) MeanCTR(p Prior) float64 {
	x, y := a.params(p)
	return x / (x + y)
}

// ThompsonOrder mengurutkan poster: ambil sampel Beta tiap poster, urutkan dari yang terbesar.
func ThompsonOrder(arms []Arm, rng *rand.Rand) []uint {
	p := EmpiricalPrior(arms)
	type s struct {
		id uint
		v  float64
	}
	list := make([]s, len(arms))
	for i, a := range arms {
		x, y := a.params(p)
		list[i] = s{a.ID, SampleBeta(rng, x, y)}
	}
	// urutan sisip sederhana (jumlah poster sedikit)
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j].v > list[j-1].v; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
	out := make([]uint, len(list))
	for i, x := range list {
		out[i] = x.id
	}
	return out
}

// ChanceBest — peluang tiap poster benar-benar yang terbaik (simulasi Monte Carlo sebanyak rounds kali).
func ChanceBest(arms []Arm, rounds int, rng *rand.Rand) map[uint]float64 {
	wins := map[uint]float64{}
	if len(arms) == 0 {
		return wins
	}
	p := EmpiricalPrior(arms)
	for r := 0; r < rounds; r++ {
		best, bestV := arms[0].ID, -1.0
		for _, a := range arms {
			x, y := a.params(p)
			if v := SampleBeta(rng, x, y); v > bestV {
				best, bestV = a.ID, v
			}
		}
		wins[best]++
	}
	for id := range wins {
		wins[id] /= float64(rounds)
	}
	return wins
}

// SampleBeta — sampel dari Beta(a, b) lewat dua sampel Gamma: X/(X+Y).
func SampleBeta(rng *rand.Rand, a, b float64) float64 {
	x := sampleGamma(rng, a)
	y := sampleGamma(rng, b)
	if x+y == 0 {
		return 0.5
	}
	return x / (x + y)
}

// sampleGamma — metode Marsaglia & Tsang (2000) untuk Gamma(shape, 1).
func sampleGamma(rng *rand.Rand, shape float64) float64 {
	if shape < 1 {
		// Gamma(a) = Gamma(a+1) · U^(1/a)
		return sampleGamma(rng, shape+1) * math.Pow(rng.Float64(), 1/shape)
	}
	d := shape - 1.0/3
	c := 1 / math.Sqrt(9*d)
	for {
		x := rng.NormFloat64()
		v := 1 + c*x
		if v <= 0 {
			continue
		}
		v = v * v * v
		u := rng.Float64()
		if u < 1-0.0331*x*x*x*x || math.Log(u) < 0.5*x*x+d*(1-v+math.Log(v)) {
			return d * v
		}
	}
}
