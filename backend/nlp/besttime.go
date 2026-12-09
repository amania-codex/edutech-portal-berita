package nlp

import (
	"math"
	"sort"
)

// ---------- Jam terbit terbaik ----------
//
// Berita yang terbit pada jam h paling banyak dibaca pada jam-jam berikutnya, lalu meredup.
// Untuk setiap jam h dihitung "jangkauan":
//
//	reach(h) = Σ_{k=0..23} e^{-k/τ} · S(h+k) / (1 + C(h+k))
//
//   - S(j): porsi pembaca kategori ini pada jam j. Profil kategori dihaluskan (Bayes) ke profil
//     seluruh situs: S(j) = (v_kat(j) + m·P(j)) / (N_kat + m), m = 200 tayangan. Kategori yang
//     datanya masih sedikit mengikuti pola situs; makin banyak datanya, makin mengikuti polanya sendiri.
//   - C(j): rata-rata berita baru per hari yang terbit pada jam j (pesaing perhatian pembaca).
//   - τ = 6 jam: berita "segar" kira-kira setengah hari.
//
// Skor akhir dinormalkan 0..100 terhadap jam terbaik.

const (
	BestTimePrior = 200.0 // m: bobot profil situs (dalam tayangan)
	bestTimeTau   = 6.0
)

type HourScore struct {
	Hour        int     `json:"hour"`
	Demand      float64 `json:"demand"`      // porsi pembaca (0..1, jumlah 24 jam = 1)
	Competition float64 `json:"competition"` // rata-rata berita baru per hari di jam ini
	Score       float64 `json:"score"`       // 0..100
}

// PublishReach menghitung skor 24 jam (indeks = jam WIB).
// cat/all: tayangan per jam untuk kategori & seluruh situs; pubs: rata-rata berita baru per hari per jam.
func PublishReach(cat, all, pubs [24]float64, m float64) [24]HourScore {
	var nAll, nCat float64
	for h := 0; h < 24; h++ {
		nAll += all[h]
		nCat += cat[h]
	}
	var out [24]HourScore
	var attn [24]float64
	for h := 0; h < 24; h++ {
		p := 1.0 / 24
		if nAll > 0 {
			p = all[h] / nAll
		}
		s := (cat[h] + m*p) / (nCat + m)
		out[h] = HourScore{Hour: h, Demand: s, Competition: pubs[h]}
		attn[h] = s / (1 + pubs[h])
	}
	best := 0.0
	var reach [24]float64
	for h := 0; h < 24; h++ {
		for k := 0; k < 24; k++ {
			reach[h] += math.Exp(-float64(k)/bestTimeTau) * attn[(h+k)%24]
		}
		best = math.Max(best, reach[h])
	}
	for h := 0; h < 24; h++ {
		if best > 0 {
			out[h].Score = 100 * reach[h] / best
		}
	}
	return out
}

// TopHours memilih n jam terbaik yang saling berjarak minimal gap jam (agar sarannya beragam).
func TopHours(scores [24]HourScore, n, gap int) []HourScore {
	order := append([]HourScore(nil), scores[:]...)
	sort.SliceStable(order, func(i, j int) bool { return order[i].Score > order[j].Score })
	var picked []HourScore
	for _, s := range order {
		if len(picked) >= n {
			break
		}
		ok := true
		for _, p := range picked {
			d := s.Hour - p.Hour
			if d < 0 {
				d = -d
			}
			if d > 12 {
				d = 24 - d
			}
			if d < gap {
				ok = false
				break
			}
		}
		if ok {
			picked = append(picked, s)
		}
	}
	return picked
}
