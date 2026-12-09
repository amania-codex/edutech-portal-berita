package handlers

// Mesin rekomendasi berbasis isi (TF-IDF + cosine similarity), disimpan di memori.
//
// Setiap berita terbit diubah menjadi vektor kata penting dari judul, tag, kategori, dan awal isi.
// Kata yang khas (jarang muncul di berita lain) berbobot lebih tinggi; kata umum Bahasa Indonesia
// dibuang. Kemiripan dua berita = hasil kali titik vektor yang sudah dinormalkan (0..1).
// Indeks dibangun ulang di latar belakang saat ada berita baru/diubah (lihat RunRecommender).

import (
	"log"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"news-portal-backend/database"
	"news-portal-backend/models"
	"news-portal-backend/nlp"
)

// tokens: kata huruf kecil, minimal 3 huruf, bukan angka murni, bukan kata umum
func tokens(text string) []string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	out := words[:0]
	for _, w := range words {
		if len([]rune(w)) < 3 || nlp.IsStopword(w) {
			continue
		}
		digits := true
		for _, r := range w {
			if !unicode.IsDigit(r) {
				digits = false
				break
			}
		}
		if !digits {
			out = append(out, w)
		}
	}
	return out
}

// recDoc — bahan mentah satu berita untuk indeks
type recDoc struct {
	ID       uint
	Slug     string
	Title    string
	Tags     string
	Category string
	Body     string
	Created  time.Time
	Views    int
}

type posting struct {
	doc uint
	w   float64
}

type recIndex struct {
	vecs     map[uint]map[int]float64 // vektor ternormalisasi per berita
	postings map[int][]posting        // kata → berita yang memuatnya
	docs     map[uint]recDoc          // tanpa Body
	maxViews int
	// untuk mengubah naskah baru (belum terbit) menjadi vektor: kata → nomor, jumlah berita per kata
	terms       map[string]int
	df          map[int]int
	n           float64
	commonLimit float64
	// pengali kualitas baca 30 hari terakhir (0,6..1,4; tidak ada = 1), lihat reader_signals.go
	quality map[uint]float64
	// peristiwa (kelompok berita satu kejadian), lihat stories.go
	stories  []storyInfo
	storyIdx map[uint]int
}

// qualityOf — pengali kualitas baca satu berita (1 bila belum ada data).
func (idx *recIndex) qualityOf(id uint) float64 {
	if q, ok := idx.quality[id]; ok {
		return q
	}
	return 1
}

const (
	maxTermsPerDoc = 40   // kata terkuat per berita (membatasi kerja & derau)
	maxDocFreq     = 0.15 // kata yang muncul di >15% berita tidak membedakan topik
	bodyWords      = 200  // hanya awal isi (paragraf pembuka paling mewakili)
)

func buildIndex(raw []recDoc) *recIndex {
	idx := &recIndex{vecs: map[uint]map[int]float64{}, postings: map[int][]posting{}, docs: map[uint]recDoc{}}
	terms := map[string]int{}
	tf := make(map[uint]map[int]float64, len(raw))
	df := map[int]int{}
	add := func(m map[int]float64, text string, weight float64) {
		for _, t := range tokens(text) {
			t = nlp.Stem(t) // "menggalang" & "galang" dianggap kata yang sama
			id, ok := terms[t]
			if !ok {
				id = len(terms)
				terms[t] = id
			}
			m[id] += weight
		}
	}
	for _, d := range raw {
		body := strings.Fields(plainText(d.Body))
		if len(body) > bodyWords {
			body = body[:bodyWords]
		}
		m := map[int]float64{}
		add(m, d.Title, 3)
		add(m, strings.ReplaceAll(d.Tags, ",", " "), 3)
		add(m, d.Category, 2)
		add(m, strings.Join(body, " "), 1)
		tf[d.ID] = m
		for t := range m {
			df[t]++
		}
		d.Body = ""
		idx.docs[d.ID] = d
		if d.Views > idx.maxViews {
			idx.maxViews = d.Views
		}
	}
	n := float64(len(raw))
	// Batas "terlalu umum": 15% berita, tetapi minimal 20 berita agar situs yang masih kecil tetap jalan
	commonLimit := math.Max(maxDocFreq*n, 20)
	idx.terms, idx.df, idx.n, idx.commonLimit = terms, df, n, commonLimit
	for id, m := range tf {
		type tw struct {
			t int
			w float64
		}
		list := make([]tw, 0, len(m))
		for t, f := range m {
			// kata yang hanya ada di satu berita tidak menghubungkan apa pun; kata terlalu umum dibuang
			if df[t] < 2 || float64(df[t]) > commonLimit {
				continue
			}
			list = append(list, tw{t, (1 + math.Log(f)) * math.Log(n/float64(df[t]))})
		}
		sort.Slice(list, func(i, j int) bool { return list[i].w > list[j].w })
		if len(list) > maxTermsPerDoc {
			list = list[:maxTermsPerDoc]
		}
		var norm float64
		for _, x := range list {
			norm += x.w * x.w
		}
		if norm == 0 {
			continue
		}
		norm = math.Sqrt(norm)
		vec := make(map[int]float64, len(list))
		for _, x := range list {
			vec[x.t] = x.w / norm
			idx.postings[x.t] = append(idx.postings[x.t], posting{id, x.w / norm})
		}
		idx.vecs[id] = vec
	}
	return idx
}

// vectorize mengubah naskah (mis. yang sedang ditulis) menjadi vektor TF-IDF dengan bobot yang sama
// seperti saat indeks dibangun, sehingga bisa dibandingkan dengan semua berita terbit.
func (idx *recIndex) vectorize(title, tags, category, body string) map[int]float64 {
	m := map[int]float64{}
	add := func(text string, weight float64) {
		for _, t := range tokens(text) {
			if id, ok := idx.terms[nlp.Stem(t)]; ok {
				m[id] += weight
			}
		}
	}
	words := strings.Fields(plainText(body))
	if len(words) > bodyWords {
		words = words[:bodyWords]
	}
	add(title, 3)
	add(strings.ReplaceAll(tags, ",", " "), 3)
	add(category, 2)
	add(strings.Join(words, " "), 1)
	type tw struct {
		t int
		w float64
	}
	list := make([]tw, 0, len(m))
	for t, f := range m {
		// sama seperti indeks: kata yang hanya ada di satu berita tidak menghubungkan apa pun
		if d := idx.df[t]; d >= 2 && float64(d) <= idx.commonLimit {
			list = append(list, tw{t, (1 + math.Log(f)) * math.Log(idx.n/float64(d))})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].w > list[j].w })
	if len(list) > maxTermsPerDoc {
		list = list[:maxTermsPerDoc]
	}
	var norm float64
	for _, x := range list {
		norm += x.w * x.w
	}
	vec := make(map[int]float64, len(list))
	if norm == 0 {
		return vec
	}
	norm = math.Sqrt(norm)
	for _, x := range list {
		vec[x.t] = x.w / norm
	}
	return vec
}

// scoreVec: kemiripan vektor q dengan semua berita (lewat indeks terbalik)
func (idx *recIndex) scoreVec(q map[int]float64) map[uint]float64 {
	scores := map[uint]float64{}
	for t, w := range q {
		for _, p := range idx.postings[t] {
			scores[p.doc] += w * p.w
		}
	}
	return scores
}

func (idx *recIndex) sim(a, b uint) float64 {
	va, vb := idx.vecs[a], idx.vecs[b]
	if len(va) > len(vb) {
		va, vb = vb, va
	}
	var s float64
	for t, w := range va {
		s += w * vb[t]
	}
	return s
}

// ---------- mesin global ----------

var (
	recMu    sync.RWMutex
	recIdx   *recIndex
	recDirty atomic.Bool
)

// MarkRecommendDirty — dipanggil saat berita dibuat/diubah/dihapus; indeks dibangun ulang sebentar lagi.
func MarkRecommendDirty() { recDirty.Store(true) }

func currentIndex() *recIndex {
	recMu.RLock()
	defer recMu.RUnlock()
	return recIdx
}

// rebuildRecommender membaca semua berita terbit lalu membangun indeks baru.
func rebuildRecommender() {
	snapshot := time.Now()
	var rows []models.Article
	if err := database.DB.Select("id", "slug", "title", "tags", "category", "content", "created_at", "view_count").
		Where("is_published = ?", true).Find(&rows).Error; err != nil {
		log.Println("Rekomendasi: gagal membaca berita:", err)
		return
	}
	raw := make([]recDoc, len(rows))
	for i, a := range rows {
		raw[i] = recDoc{ID: a.ID, Slug: a.Slug, Title: a.Title, Tags: a.Tags, Category: a.Category, Body: a.Content, Created: a.CreatedAt, Views: a.ViewCount}
	}
	idx := buildIndex(raw)
	idx.quality = qualityBoosts(30)
	idx.stories, idx.storyIdx = buildStories(idx)
	recMu.Lock()
	recIdx = idx
	recMu.Unlock()
	// sesudah indeks rekomendasi: begitu berita bisa dicari, cek berita ganda juga sudah mengenalnya
	buildTextModels(rows, snapshot) // indeks pencarian BM25 + Naive Bayes kategori (ai_engine.go)
}

// RunRecommender membangun indeks saat backend menyala, lalu memperbaruinya bila ada perubahan
// (paling cepat tiap 10 detik) dan setiap 30 menit untuk memperbarui jumlah tayangan.
func RunRecommender() {
	defer func() {
		if r := recover(); r != nil {
			log.Println("Rekomendasi berhenti:", r)
		}
	}()
	trainSentiment() // Naive Bayes komentar (ai_engine.go)
	start := time.Now()
	rebuildRecommender()
	if idx := currentIndex(); idx != nil {
		log.Printf("Rekomendasi: indeks %d berita siap (%s)", len(idx.vecs), time.Since(start).Round(time.Millisecond))
	}
	last := time.Now()
	for {
		time.Sleep(10 * time.Second)
		if recDirty.Swap(false) || time.Since(last) > 30*time.Minute {
			rebuildRecommender()
			last = time.Now()
		}
	}
}
