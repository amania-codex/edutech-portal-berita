package nlp

import (
	"math"
	"testing"
)

func TestKualitasBaca(t *testing.T) {
	exp := 300.0 // berita ±5 menit
	cases := []struct {
		name       string
		sec, depth float64
		lo, hi     float64
		full       bool
	}{
		{"pentalan: 2 detik, baru judul", 2, 0.05, 0, 0.05, false},
		{"membaca setengah", 90, 0.5, 0.45, 0.55, false},
		{"dibaca tuntas", 200, 0.95, 0.97, 1, true},
		{"gulir cepat sampai bawah tanpa membaca", 20, 1, 0.5, 0.65, false},
		{"tab ditinggal lama tanpa digulir", 1800, 0.1, 0.5, 0.6, false},
	}
	for _, c := range cases {
		q := ReadQuality(c.sec, c.depth, exp)
		if q < c.lo || q > c.hi {
			t.Errorf("%s: kualitas %.3f di luar %.2f..%.2f", c.name, q, c.lo, c.hi)
		}
		if FullRead(c.sec, c.depth, exp) != c.full {
			t.Errorf("%s: tuntas = %v", c.name, !c.full)
		}
	}
	// nilai aneh dari browser tetap aman
	if q := ReadQuality(-5, math.NaN(), 0); q != 0 {
		t.Errorf("masukan rusak → %.3f", q)
	}
	if q := ReadQuality(10, 7, 10); q > 1 {
		t.Errorf("kedalaman > 1 → %.3f", q)
	}
}

func TestKualitasBayes(t *testing.T) {
	prior := 0.5
	// satu pembaca yang membaca habis tidak langsung mengalahkan berita dengan 200 pembaca setia
	satu := SmoothedQuality(1, 1, prior, 10)
	banyak := SmoothedQuality(0.8*200, 200, prior, 10)
	if satu >= banyak {
		t.Fatalf("1 pembaca %.3f ≥ 200 pembaca %.3f", satu, banyak)
	}
	if SmoothedQuality(0, 0, prior, 10) != prior {
		t.Fatal("tanpa data harus = prior")
	}
	if b := QualityBoost(2, 0.5); b != 1.4 {
		t.Fatalf("boost dibatasi 1,4, dapat %.2f", b)
	}
	if b := QualityBoost(0.1, 0.5); b != 0.6 {
		t.Fatalf("boost dibatasi 0,6, dapat %.2f", b)
	}
	if b := QualityBoost(0.5, 0); b != 1 {
		t.Fatalf("tanpa prior → 1, dapat %.2f", b)
	}
	if InterestWeight(0) != 0.65 || InterestWeight(1) != 1 || InterestWeight(0.01) >= 0.65 {
		t.Fatal("bobot minat salah")
	}
}

func TestTrendNaikDaun(t *testing.T) {
	site := 0.5 // berita biasa: 0,5 tayangan/jam
	w := 4.0
	// berita besar yang memang selalu ramai (100/jam) dan sekarang tetap 100/jam → tidak naik daun
	stabil, _ := TrendZ(TrendInput{Recent: 400, Window: w, PastViews: 100 * 160, PastHours: 160}, site)
	// berita yang biasanya sepi (1/jam) lalu tiba-tiba 40/jam → naik daun
	lonjak, e := TrendZ(TrendInput{Recent: 160, Window: w, PastViews: 160, PastHours: 160}, site)
	// (stabil sedikit positif karena prior 24 jam laju situs menarik laju normalnya ke bawah)
	if !(lonjak > 10 && math.Abs(stabil) < 3 && lonjak > 10*stabil) {
		t.Fatalf("lonjakan z=%.2f (E=%.1f), stabil z=%.2f", lonjak, e, stabil)
	}
	// berita baru tanpa masa lalu dibandingkan dengan laju situs
	baru, eb := TrendZ(TrendInput{Recent: 12, Window: w}, site)
	if eb != site*w || baru < 4 {
		t.Fatalf("berita baru z=%.2f E=%.2f", baru, eb)
	}
	// 1 tayangan saja tidak boleh dianggap trending
	if z, _ := TrendZ(TrendInput{Recent: 1, Window: w}, site); z > 1 {
		t.Fatalf("1 tayangan z=%.2f", z)
	}
	if Median([]float64{5, 1, 100}) != 5 || Median([]float64{1, 3}) != 2 || Median(nil) != 0 {
		t.Fatal("median salah")
	}
}
