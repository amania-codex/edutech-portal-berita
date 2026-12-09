package nlp

import (
	"sort"
	"strings"
	"unicode"
)

// ---------- Saran pencarian saat mengetik (autocomplete) ----------
//
// Kata terakhir yang sedang diketik dilengkapi dengan kata di indeks yang diawali huruf-huruf itu
// ("pendi" → "pendidikan", "pendidik"), lalu setiap calon kalimat pencarian ("beasiswa pendidikan")
// diuji ke indeks BM25: hanya saran yang benar-benar menemukan berita yang ditampilkan, diurutkan
// dari yang menemukan berita terbanyak. Bentuk kata yang sama akarnya cukup tampil sekali.
// Calon kata diambil dari kosakata JUDUL & TAG berita (lebih bermakna daripada kata di isi seperti
// "katanya"), dan pasangan kata yang memang berurutan di judul ("banjir" → "bandang") didahulukan.
// Bila tidak ada kata judul yang cocok, dipakai kosakata isi; bila tetap tidak ada (salah ketik),
// dipakai koreksi ejaan (Correct).

// Suggestion — satu saran kalimat pencarian beserta jumlah berita yang ditemukannya.
type Suggestion struct {
	Text  string `json:"text"`
	Count int    `json:"count"`
}

const (
	suggestMinPrefix  = 2
	suggestCandidates = 12 // calon kata terbanyak yang diuji ke indeks
)

// addTitlePhrases mencatat kata & pasangan kata berurutan dari judul/tag (kata sambung dilewati).
func (idx *SearchIndex) addTitlePhrases(text string) {
	prev := ""
	for _, w := range Words(text) {
		if len(w) < 2 || stopwords[w] || allDigits(w) {
			prev = ""
			continue
		}
		idx.titleWords[w]++
		if prev != "" {
			if idx.titleNext[prev] == nil {
				idx.titleNext[prev] = map[string]int{}
			}
			idx.titleNext[prev][w]++
		}
		prev = w
	}
}

// Suggest mengembalikan paling banyak n saran untuk query yang sedang diketik.
func (idx *SearchIndex) Suggest(query string, n int) []Suggestion {
	out := []Suggestion{}
	if idx == nil || len(idx.ids) == 0 || n <= 0 {
		return out
	}
	q := strings.ToLower(query)
	// kata terakhir sudah selesai diketik (diakhiri spasi) → tidak ada yang perlu dilengkapi
	if q == "" || unicode.IsSpace(rune(q[len(q)-1])) {
		return out
	}
	words := Words(q)
	if len(words) == 0 {
		return out
	}
	prefix := words[len(words)-1]
	head := strings.Join(words[:len(words)-1], " ")
	if len([]rune(prefix)) < suggestMinPrefix || allDigits(prefix) {
		return out
	}

	type cand struct {
		word string
		freq int
	}
	typed := map[string]bool{}
	for _, w := range words[:len(words)-1] {
		typed[w] = true
	}
	var cands []cand
	for i, vocab := range []map[string]int{idx.titleWords, idx.words} {
		for w, f := range vocab {
			// kata isi yang sangat jarang (≤ 3 kali) biasanya salah ketik di naskah lama
			if strings.HasPrefix(w, prefix) && !typed[w] && (i == 0 || f > 3) {
				cands = append(cands, cand{w, f})
			}
		}
		if len(cands) > 0 {
			break
		}
	}
	if len(cands) == 0 {
		if fix := idx.Correct(prefix); fix != "" {
			cands = append(cands, cand{fix, idx.words[fix]})
		}
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].freq != cands[j].freq {
			return cands[i].freq > cands[j].freq
		}
		return cands[i].word < cands[j].word
	})
	if len(cands) > suggestCandidates {
		cands = cands[:suggestCandidates]
	}
	// pasangan kata yang berurutan di judul ("banjir" → "bandang") selalu ikut diuji, meski kata itu jarang
	if len(words) > 1 {
		have := map[string]bool{}
		for _, c := range cands {
			have[c.word] = true
		}
		for w, f := range idx.titleNext[words[len(words)-2]] {
			if strings.HasPrefix(w, prefix) && !have[w] && !typed[w] {
				cands = append(cands, cand{w, f})
			}
		}
	}

	type scored struct {
		Suggestion
		phrase int // berapa kali pasangan (kata sebelumnya, kata ini) muncul berurutan di judul/tag
		freq   int
		stem   string
	}
	prev := ""
	if len(words) > 1 {
		prev = words[len(words)-2]
	}
	var list []scored
	tried := map[string]bool{}
	try := func(c cand) {
		if tried[c.word] {
			return
		}
		tried[c.word] = true
		text := strings.TrimSpace(head + " " + c.word)
		res := idx.Search(text, 0)
		if len(res.IDs) == 0 {
			return
		}
		if res.Corrected != "" {
			// kata yang disarankan sendiri tidak boleh berubah diam-diam ("kutha" → "kota")
			fixed := Words(res.Corrected)
			if len(fixed) == 0 || fixed[len(fixed)-1] != c.word {
				return
			}
			text = res.Corrected // kata sebelumnya ikut dikoreksi
		}
		list = append(list, scored{Suggestion{text, len(res.IDs)}, idx.titleNext[prev][c.word], c.freq, Stem(c.word)})
	}
	for _, c := range cands {
		try(c)
	}
	// semua calon gugur (mis. "pendidkan" salah ketik) → coba sekali kata hasil koreksi ejaan
	if len(list) == 0 {
		if fix := idx.Correct(prefix); fix != "" && !typed[fix] {
			try(cand{fix, idx.words[fix]})
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].phrase != list[j].phrase {
			return list[i].phrase > list[j].phrase
		}
		if list[i].Count != list[j].Count {
			return list[i].Count > list[j].Count
		}
		return list[i].freq > list[j].freq
	})
	seenStem := map[string]bool{}
	seenText := map[string]bool{}
	for _, s := range list {
		if seenStem[s.stem] || seenText[s.Text] {
			continue
		}
		seenStem[s.stem], seenText[s.Text] = true, true
		out = append(out, s.Suggestion)
		if len(out) >= n {
			break
		}
	}
	return out
}
