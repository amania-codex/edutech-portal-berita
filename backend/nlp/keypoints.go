package nlp

import (
	"regexp"
	"sort"
	"strings"
)

// ---------- Inti berita: poin-poin terpenting untuk pembaca (TextRank + penyaring kemiripan) ----------
//
// Kalimat diberi skor TextRank (lihat textrank.go), lalu dipilih yang tertinggi dengan syarat:
//   - panjangnya wajar (40–320 huruf) dan bukan keterangan foto/"baca juga"/nama penulis
//   - tidak mengulang poin yang sudah terpilih (kemiripan kata Jaccard < 0,5)
// Poin disusun sesuai urutan aslinya agar alur beritanya tetap runtut.
// Berita pendek (< 6 kalimat atau < 150 kata) tidak perlu ringkasan → nil.

const (
	keyPointMinRunes = 40
	keyPointMaxRunes = 320
	keyPointMaxSim   = 0.5
)

// dateline berita: "PURBALINGGA, EDUKATOR -- " / "PURWOKERTO, EDUKATOR – " di awal paragraf pertama
var datelineRe = regexp.MustCompile(`^[A-Z][A-Z .'-]{2,},\s*[A-Za-z]+\s*[-–—]+\s*`)

// stripDateline membuang keterangan foto di atas dateline (hanya di 4 baris pertama)
// dan awalan dateline-nya.
func stripDateline(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if i >= 4 {
			break
		}
		if datelineRe.MatchString(strings.TrimSpace(l)) {
			lines = lines[i:]
			lines[0] = datelineRe.ReplaceAllString(strings.TrimSpace(lines[0]), "")
			break
		}
	}
	return strings.Join(lines, "\n")
}

var keyPointSkip = []string{"baca juga", "foto:", "foto :", "sumber:", "sumber :", "editor:", "penulis:", "reporter:", "kontributor:", "(foto", "dok.", "ilustrasi"}

func keyPointCandidate(s string) bool {
	n := len([]rune(s))
	if n < keyPointMinRunes || n > keyPointMaxRunes {
		return false
	}
	low := strings.ToLower(s)
	for _, p := range keyPointSkip {
		if strings.Contains(low, p) {
			return false
		}
	}
	// kalimat tanpa akhir kalimat biasanya judul kecil/keterangan, bukan isi
	last := []rune(strings.TrimRight(s, `"'”’) `))
	if len(last) == 0 {
		return false
	}
	switch last[len(last)-1] {
	case '.', '!', '?':
		return true
	}
	return false
}

func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for t := range a {
		if b[t] {
			inter++
		}
	}
	return float64(inter) / float64(len(a)+len(b)-inter)
}

// KeyPoints mengambil n poin terpenting dari teks berita (teks polos, paragraf dipisah baris baru).
func KeyPoints(text string, n int) []string {
	text = stripDateline(text)
	sents := Sentences(text)
	if len(sents) < 6 || len(Words(text)) < 150 || n <= 0 {
		return nil
	}
	ranked := TextRank(sents)
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].Score != ranked[j].Score {
			return ranked[i].Score > ranked[j].Score
		}
		return ranked[i].Index < ranked[j].Index
	})
	type pick struct {
		idx   int
		text  string
		terms map[string]bool
	}
	var picked []pick
	for _, r := range ranked {
		if len(picked) >= n {
			break
		}
		if !keyPointCandidate(r.Text) {
			continue
		}
		terms := map[string]bool{}
		for _, t := range Terms(r.Text) {
			terms[t] = true
		}
		if len(terms) < 4 {
			continue
		}
		dup := false
		for _, p := range picked {
			if jaccard(terms, p.terms) >= keyPointMaxSim {
				dup = true
				break
			}
		}
		if !dup {
			picked = append(picked, pick{r.Index, r.Text, terms})
		}
	}
	if len(picked) < 2 {
		return nil
	}
	sort.Slice(picked, func(i, j int) bool { return picked[i].idx < picked[j].idx })
	out := make([]string, len(picked))
	for i, p := range picked {
		out[i] = p.text
	}
	return out
}
