package handlers

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTokensBuangKataUmum(t *testing.T) {
	got := strings.Join(tokens("Ketua Panitia mengatakan bahwa Unsoed dan KAUNSOED akan menggelar 2026 Temu-Alumni di Purwokerto."), " ")
	want := "ketua panitia unsoed kaunsoed menggelar temu alumni purwokerto"
	if got != want {
		t.Fatalf("token = %q, ingin %q", got, want)
	}
}

func TestKemiripanIsiDanKeragaman(t *testing.T) {
	now := time.Now()
	docs := []recDoc{
		{ID: 1, Title: "Unsoed gelar temu alumni", Tags: "Unsoed, alumni", Category: "Kampus", Body: "Temu alumni Unsoed di Purwokerto membahas dana abadi alumni.", Created: now},
		{ID: 2, Title: "Alumni Unsoed galang dana abadi", Tags: "Unsoed, alumni", Category: "Kampus", Body: "Keluarga alumni Unsoed menggalang dana abadi universitas.", Created: now},
		{ID: 3, Title: "Alumni Unsoed galang dana abadi kampus", Tags: "Unsoed, alumni", Category: "Kampus", Body: "Keluarga alumni Unsoed menggalang dana abadi universitas kampus.", Created: now},
		{ID: 4, Title: "Gerhana bulan total malam ini", Tags: "gerhana, astronomi", Category: "Sains", Body: "Gerhana bulan total dapat diamati dari Purbalingga.", Created: now},
		{ID: 5, Title: "Tahapan gerhana bulan", Tags: "gerhana, astronomi", Category: "Sains", Body: "Gerhana bulan terdiri dari beberapa tahapan.", Created: now},
		{ID: 6, Title: "Pramuka Purbalingga pesta siaga", Tags: "pramuka", Category: "Sekolah", Body: "Pesta siaga pramuka di Purbalingga.", Created: now},
		{ID: 7, Title: "Lomba pramuka penggalang", Tags: "pramuka", Category: "Sekolah", Body: "Lomba pramuka penggalang tingkat kwarran.", Created: now},
	}
	idx := buildIndex(docs)
	if s := idx.sim(1, 2); s <= idx.sim(1, 4) || s <= idx.sim(1, 6) {
		t.Fatalf("berita alumni harus paling mirip dengan berita alumni: alumni=%.3f gerhana=%.3f pramuka=%.3f", s, idx.sim(1, 4), idx.sim(1, 6))
	}
	if idx.sim(4, 5) <= 0.2 {
		t.Fatalf("dua berita gerhana harus mirip: %.3f", idx.sim(4, 5))
	}
	scores := idx.scoreVec(idx.vecs[4])
	if scores[5] <= scores[1] {
		t.Fatalf("tetangga berita gerhana salah: %v", scores)
	}
	// Keragaman: kandidat 2 & 3 hampir sama; yang terpilih kedua harus dari topik lain
	cands := []candidate{{id: 2, score: 0.9}, {id: 3, score: 0.89}, {id: 4, score: 0.5}}
	if got := pickDiverse(idx, cands, 2); len(got) != 2 || got[0] != 2 || got[1] != 4 {
		t.Fatalf("pilihan beragam = %v, ingin [2 4]", got)
	}
}

// Dengan arsip asli: berita Unsoed harus bertetangga dengan berita Unsoed lain, dan indeks cepat dibangun.
func TestArsipAsli(t *testing.T) {
	f, err := os.Open("../database/seed/berita.json.gz")
	if err != nil {
		t.Skip("arsip tidak ada")
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var seed struct {
		Articles []struct {
			Title, Tags, Category, Content, Slug string
		} `json:"articles"`
	}
	if err := json.NewDecoder(zr).Decode(&seed); err != nil {
		t.Fatal(err)
	}
	docs := make([]recDoc, len(seed.Articles))
	target := uint(0)
	for i, a := range seed.Articles {
		docs[i] = recDoc{ID: uint(i + 1), Title: a.Title, Tags: a.Tags, Category: a.Category, Body: a.Content, Created: time.Now()}
		if strings.HasPrefix(a.Slug, "unsoed-perkuat-sinergi-dengan-alumni") {
			target = uint(i + 1)
		}
	}
	start := time.Now()
	idx := buildIndex(docs)
	took := time.Since(start)
	if took > 20*time.Second {
		t.Fatalf("indeks terlalu lambat: %s", took)
	}
	if target == 0 {
		t.Skip("berita contoh tidak ada")
	}
	type pair struct {
		id uint
		s  float64
	}
	var top []pair
	for id, s := range idx.scoreVec(idx.vecs[target]) {
		if id != target {
			top = append(top, pair{id, s})
		}
	}
	for i := 0; i < len(top); i++ {
		for j := i + 1; j < len(top); j++ {
			if top[j].s > top[i].s {
				top[i], top[j] = top[j], top[i]
			}
		}
		if i == 5 {
			break
		}
	}
	hits := 0
	for _, p := range top[:6] {
		title := strings.ToLower(seed.Articles[p.id-1].Title + " " + seed.Articles[p.id-1].Tags)
		t.Logf("%.3f  %s", p.s, seed.Articles[p.id-1].Title)
		if strings.Contains(title, "unsoed") || strings.Contains(title, "alumni") {
			hits++
		}
	}
	t.Logf("indeks %d berita dalam %s", len(idx.vecs), took.Round(time.Millisecond))
	if hits < 4 {
		t.Fatalf("hanya %d dari 6 tetangga yang tentang Unsoed/alumni", hits)
	}
}
