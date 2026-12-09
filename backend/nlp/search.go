package nlp

import (
	"math"
	"sort"
	"strings"
)

// ---------- Pencarian: Okapi BM25 (varian BM25F berbobot per bagian) ----------
//
// skor(D, Q) = Σ IDF(q) · tf·(k1+1) / (tf + k1·(1 − b + b·|D|/avgdl))
// IDF(q)     = ln(1 + (N − df + 0,5) / (df + 0,5))
//
// tf dihitung berbobot: kata di judul ×3, di tag ×2, di ringkasan/isi ×1, sehingga berita yang
// judulnya memuat kata kunci naik ke atas. Semua kata di-stem dulu ("mendidik" menemukan
// "pendidikan"). Kata kunci yang tidak ada di indeks dikoreksi otomatis: awalan kata
// ("pendid" → "pendidikan") atau jarak Levenshtein terdekat ("pendidkan" → "pendidikan").

const (
	bm25K1 = 1.2
	bm25B  = 0.75
)

// SearchDoc — bahan satu berita untuk indeks pencarian.
type SearchDoc struct {
	ID    uint
	Title string
	Tags  string
	Text  string // ringkasan + isi (teks biasa)
}

type hit struct {
	doc int32
	tf  float32
}

// SearchIndex — indeks terbalik BM25. Aman dibaca bersamaan setelah dibangun.
type SearchIndex struct {
	ids      []uint
	docLen   []float32
	avgLen   float64
	postings map[string][]hit
	words    map[string]int // kata asli (belum di-stem) → frekuensi, untuk koreksi ejaan
	byLen    map[int][]string
	// kosakata judul & tag (untuk saran saat mengetik): kata → jumlah, dan pasangan kata berurutan
	titleWords map[string]int
	titleNext  map[string]map[string]int
}

// BuildSearchIndex membangun indeks dari daftar berita.
func BuildSearchIndex(docs []SearchDoc) *SearchIndex {
	idx := &SearchIndex{postings: map[string][]hit{}, words: map[string]int{}, byLen: map[int][]string{},
		titleWords: map[string]int{}, titleNext: map[string]map[string]int{}}
	var total float64
	for i, d := range docs {
		tf := map[string]float64{}
		var length float64
		add := func(text string, weight float64) {
			for _, w := range Words(text) {
				if len(w) < 2 || stopwords[w] {
					continue
				}
				if len(w) >= 3 && !allDigits(w) {
					idx.words[w]++
				}
				tf[Stem(w)] += weight
				length += weight
			}
		}
		add(d.Title, 3)
		add(strings.ReplaceAll(d.Tags, ",", " "), 2)
		idx.addTitlePhrases(d.Title)
		for _, tag := range strings.Split(d.Tags, ",") {
			idx.addTitlePhrases(tag)
		}
		add(d.Text, 1)
		idx.ids = append(idx.ids, d.ID)
		idx.docLen = append(idx.docLen, float32(length))
		total += length
		for t, f := range tf {
			idx.postings[t] = append(idx.postings[t], hit{int32(i), float32(f)})
		}
	}
	if len(docs) > 0 {
		idx.avgLen = total / float64(len(docs))
	}
	for w := range idx.words {
		n := len([]rune(w))
		idx.byLen[n] = append(idx.byLen[n], w)
	}
	return idx
}

// Size — jumlah berita & kata unik (setelah stem) di indeks.
func (idx *SearchIndex) Size() (docs, terms int) { return len(idx.ids), len(idx.postings) }

// SearchResult — hasil pencarian terurut dari yang paling relevan.
type SearchResult struct {
	IDs       []uint
	Scores    []float64
	Corrected string // kata kunci setelah dikoreksi ("" bila tidak ada koreksi)
}

// Search mencari berita paling relevan untuk query (maksimal limit hasil).
// Berita harus memuat sebagian besar kata kunci (≤2 kata: semua; 3–4 kata: semua kecuali satu; dst.).
func (idx *SearchIndex) Search(query string, limit int) SearchResult {
	var res SearchResult
	if idx == nil || len(idx.ids) == 0 {
		return res
	}
	words := Words(query)
	var terms []string
	var shown []string
	changed := false
	seen := map[string]bool{}
	for _, w := range words {
		if stopwords[w] && len(words) > 1 {
			continue
		}
		t := Stem(w)
		if fix := idx.Correct(w); fix != "" {
			t, changed = Stem(fix), true
			w = fix
		}
		shown = append(shown, w)
		if !seen[t] {
			seen[t] = true
			terms = append(terms, t)
		}
	}
	if len(terms) == 0 {
		return res
	}
	if changed {
		res.Corrected = strings.Join(shown, " ")
	}
	need := len(terms)
	if need >= 3 {
		need = int(math.Ceil(float64(need) * 0.75))
	}
	n := float64(len(idx.ids))
	scores := map[int32]float64{}
	matched := map[int32]int{}
	for _, t := range terms {
		list := idx.postings[t]
		if len(list) == 0 {
			continue
		}
		df := float64(len(list))
		idf := math.Log(1 + (n-df+0.5)/(df+0.5))
		for _, h := range list {
			tf := float64(h.tf)
			norm := 1 - bm25B + bm25B*float64(idx.docLen[h.doc])/idx.avgLen
			scores[h.doc] += idf * tf * (bm25K1 + 1) / (tf + bm25K1*norm)
			matched[h.doc]++
		}
	}
	type pair struct {
		doc   int32
		score float64
	}
	list := make([]pair, 0, len(scores))
	for d, s := range scores {
		if matched[d] >= need {
			list = append(list, pair{d, s})
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return idx.ids[list[i].doc] > idx.ids[list[j].doc] // sama relevan: yang lebih baru dulu
	})
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	for _, p := range list {
		res.IDs = append(res.IDs, idx.ids[p.doc])
		res.Scores = append(res.Scores, p.score)
	}
	return res
}

// Correct mencari kata di indeks yang paling mungkin dimaksud (kosong bila kata sudah benar / tidak ada yang dekat).
// Kata yang tidak ada di indeks selalu dicoba dikoreksi. Kata yang ada tetapi sangat jarang (≤ 3 kali — biasanya
// salah ketik di naskah lama, mis. "pendidkan") dikoreksi bila ada kata mirip yang ≥ 20× lebih sering.
func (idx *SearchIndex) Correct(word string) string {
	word = strings.ToLower(word)
	n := len([]rune(word))
	if n < 4 || allDigits(word) || stopwords[word] {
		return ""
	}
	own := idx.words[word]
	if own > 3 || (own == 0 && idx.postings[Stem(word)] != nil) {
		return "" // kata umum, atau bentuk lain dari kata yang ada ("mendidik" → "didik")
	}
	minFreq := 1
	if own > 0 {
		minFreq = own * 20
	}
	// 1) awalan kata yang sedang diketik: "pendid" → kata terbanyak yang diawali "pendid"
	best, bestFreq := "", 0
	if n >= 5 {
		for w, f := range idx.words {
			if f >= minFreq && f > bestFreq && w != word && strings.HasPrefix(w, word) {
				best, bestFreq = w, f
			}
		}
		if best != "" {
			return best
		}
	}
	// 2) salah ketik: jarak Levenshtein ≤ 1 (kata ≤ 6 huruf) atau ≤ 2 (kata lebih panjang)
	maxDist := 1
	if n >= 7 {
		maxDist = 2
	}
	bestDist := maxDist + 1
	for l := n - maxDist; l <= n+maxDist; l++ {
		for _, w := range idx.byLen[l] {
			f := idx.words[w]
			if f < minFreq || w == word {
				continue
			}
			d := Levenshtein(word, w, maxDist)
			if d < bestDist || (d == bestDist && f > bestFreq) {
				best, bestDist, bestFreq = w, d, f
			}
		}
	}
	if bestDist <= maxDist {
		return best
	}
	return ""
}

// Levenshtein — jumlah minimum sisip/hapus/ganti huruf untuk mengubah a menjadi b.
// Berhenti lebih awal (mengembalikan max+1) bila jaraknya pasti melebihi max.
func Levenshtein(a, b string, max int) int {
	ra, rb := []rune(a), []rune(b)
	if d := len(ra) - len(rb); d > max || -d > max {
		return max + 1
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		rowMin := cur[0]
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if cur[j] < rowMin {
				rowMin = cur[j]
			}
		}
		if rowMin > max {
			return max + 1
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}
