package nlp

import (
	"math"
	"testing"
	"time"
)

func unit(m map[int]float64) map[int]float64 {
	var n float64
	for _, w := range m {
		n += w * w
	}
	n = math.Sqrt(n)
	for k := range m {
		m[k] /= n
	}
	return m
}

func TestPengelompokanPeristiwa(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 6, d, 9, 0, 0, 0, time.UTC) }
	// 1..3: banjir (kata 1,2,3 dominan) berselang 1–3 hari; 4: banjir lagi tetapi 20 hari kemudian
	// 5..6: topik lain; 7: hampir kosong
	items := []StoryItem{
		{ID: 1, At: day(1), Vec: unit(map[int]float64{1: 3, 2: 2, 3: 1, 9: 1})},
		{ID: 5, At: day(2), Vec: unit(map[int]float64{20: 3, 21: 2})},
		{ID: 2, At: day(2), Vec: unit(map[int]float64{1: 3, 2: 1, 3: 2, 10: 1})},
		{ID: 3, At: day(5), Vec: unit(map[int]float64{1: 2, 2: 2, 3: 1, 11: 2})},
		{ID: 6, At: day(6), Vec: unit(map[int]float64{20: 2, 22: 1})},
		{ID: 4, At: day(25), Vec: unit(map[int]float64{1: 3, 2: 2, 3: 1})},
		{ID: 7, At: day(7), Vec: map[int]float64{}},
	}
	got := ClusterStories(items, 0.3, 7*24*time.Hour, 3)
	if len(got) != 1 {
		t.Fatalf("mau 1 peristiwa, dapat %d: %v", len(got), got)
	}
	var ids []uint
	for _, i := range got[0] {
		ids = append(ids, items[i].ID)
	}
	if len(ids) != 3 || ids[0] != 1 || ids[1] != 2 || ids[2] != 3 {
		t.Errorf("anggota peristiwa (urut waktu) mau [1 2 3], dapat %v", ids)
	}
	// ambang lebih ketat → tidak ada yang cukup mirip
	if got := ClusterStories(items, 0.99, 7*24*time.Hour, 3); len(got) != 0 {
		t.Errorf("ambang 0,99 seharusnya tanpa peristiwa, dapat %v", got)
	}
	// minSize 2 → topik lain (5 & 6) juga jadi peristiwa
	if got := ClusterStories(items, 0.3, 7*24*time.Hour, 2); len(got) != 2 {
		t.Errorf("minSize 2: mau 2 peristiwa, dapat %d", len(got))
	}
}
