package nlp

import (
	"math"
	"sort"
)

// ---------- Trending "naik daun" (z-score Poisson terhadap laju normal) ----------
//
// Trending lama memakai jumlah tayangan, sehingga berita besar bertahan di atas berhari-hari dan
// berita yang baru melonjak sulit muncul. Sekarang yang diukur adalah lonjakan:
//
//   laju normal  λ  = (tayangan lampau + m × laju situs) / (jam lampau + m)      (rata-rata Bayes)
//   harapan      E  = λ × W                (W = jumlah bobot jam pada jendela terbaru)
//   lonjakan     z  = (R − E) / √(E + 1)   (R = tayangan terbaru berbobot; tayangan ≈ Poisson)
//
// Berita yang tayangannya sekarang jauh di atas kebiasaannya mendapat z besar. Berita baru (belum
// punya masa lalu) dibandingkan dengan laju berita pada umumnya (laju situs), dengan kekuatan
// setara m = 24 jam data. +1 di penyebut menjaga berita bertayangan sangat kecil tidak meledak.

// TrendInput — data satu berita.
type TrendInput struct {
	Recent    float64 // tayangan jendela terbaru, berbobot (jam terbaru paling berat)
	Window    float64 // jumlah bobot jam pada jendela terbaru (= "jam efektif")
	PastViews float64 // tayangan sebelum jendela terbaru
	PastHours float64 // lamanya masa lampau yang dihitung (jam)
}

const trendPriorHours = 24

// TrendZ menghitung skor lonjakan z dan tayangan yang diharapkan E.
func TrendZ(in TrendInput, siteRate float64) (z, expected float64) {
	if siteRate < 0 {
		siteRate = 0
	}
	past := math.Max(0, in.PastHours)
	rate := (math.Max(0, in.PastViews) + trendPriorHours*siteRate) / (past + trendPriorHours)
	expected = rate * in.Window
	z = (in.Recent - expected) / math.Sqrt(expected+1)
	return z, expected
}

// Median — nilai tengah (0 bila kosong). Dipakai untuk laju situs agar tidak tertarik satu berita viral.
func Median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}
