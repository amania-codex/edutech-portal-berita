package nlp

import "testing"

func TestJamTerbitTerbaik(t *testing.T) {
	var all, cat, pubs [24]float64
	for h := range all {
		all[h] = 10
	}
	// pembaca situs ramai pukul 19–21
	all[19], all[20], all[21] = 300, 300, 250
	s := PublishReach(cat, all, pubs, BestTimePrior)
	top := TopHours(s, 3, 2)
	if top[0].Hour != 18 && top[0].Hour != 19 {
		t.Fatalf("jam terbaik %d, mau 18/19: %+v", top[0].Hour, top)
	}
	if top[0].Score < 99.999 {
		t.Errorf("skor terbaik harus 100, dapat %.1f", top[0].Score)
	}
	for i := range top {
		for j := i + 1; j < len(top); j++ {
			d := top[i].Hour - top[j].Hour
			if d < 0 {
				d = -d
			}
			if d < 2 || d > 22 {
				t.Errorf("saran terlalu berdekatan: %d & %d", top[i].Hour, top[j].Hour)
			}
		}
	}

	// kategori dengan data banyak ramai di pagi hari → ikut polanya sendiri
	cat[7], cat[8] = 2000, 2000
	s = PublishReach(cat, all, pubs, BestTimePrior)
	if b := TopHours(s, 1, 2)[0].Hour; b < 6 || b > 8 {
		t.Errorf("kategori pagi: jam terbaik %d, mau 6–8", b)
	}
	// kategori dengan data sedikit → mengikuti pola situs
	var few [24]float64
	few[7] = 5
	s = PublishReach(few, all, pubs, BestTimePrior)
	if b := TopHours(s, 1, 2)[0].Hour; b != 18 && b != 19 {
		t.Errorf("kategori sepi: jam terbaik %d, mau ikut situs (18/19)", b)
	}

	// pukul 18–19 penuh berita baru → geser ke 20 yang sama ramai pembacanya tapi lebih lengang
	var crowded [24]float64
	crowded[18], crowded[19] = 8, 8
	s = PublishReach([24]float64{}, all, crowded, BestTimePrior)
	if b := TopHours(s, 1, 2)[0].Hour; b != 20 {
		t.Errorf("jam padat pesaing: terbaik %d, mau 20", b)
	}
}
