package nlp

import (
	"math"
	"regexp"
	"sort"
	"strings"
)

// ---------- Ringkasan otomatis: TextRank (Mihalcea & Tarau, 2004) ----------
//
// Setiap kalimat menjadi simpul graf. Bobot sisi = kemiripan dua kalimat:
//   sim(Si, Sj) = |kata yang sama| / (ln|Si| + ln|Sj|)
// Skor kalimat dihitung seperti PageRank (faktor redaman d = 0,85) sampai stabil:
//   WS(Vi) = (1 − d) + d · Σ_j [ w_ji / Σ_k w_jk ] · WS(Vj)
// Kalimat berskor tertinggi diambil lalu disusun ulang sesuai urutan aslinya.

var sentenceEnd = regexp.MustCompile(`([.!?])\s+`)

// Sentences memecah teks menjadi kalimat (titik/tanda seru/tanda tanya diikuti spasi, atau baris baru).
func Sentences(text string) []string {
	var out []string
	for _, para := range strings.Split(text, "\n") {
		marked := sentenceEnd.ReplaceAllString(para, "$1\x00")
		for _, s := range strings.Split(marked, "\x00") {
			if s = strings.TrimSpace(s); len([]rune(s)) >= 20 {
				out = append(out, s)
			}
		}
	}
	return out
}

// RankedSentence — kalimat beserta skor TextRank-nya.
type RankedSentence struct {
	Index int     `json:"index"`
	Text  string  `json:"text"`
	Score float64 `json:"score"`
}

// TextRank menghitung skor setiap kalimat.
func TextRank(sentences []string) []RankedSentence {
	n := len(sentences)
	sets := make([]map[string]bool, n)
	for i, s := range sentences {
		sets[i] = map[string]bool{}
		for _, t := range Terms(s) {
			sets[i][t] = true
		}
	}
	w := make([][]float64, n)
	out := make([]float64, n) // jumlah bobot keluar tiap simpul
	for i := range w {
		w[i] = make([]float64, n)
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if len(sets[i]) < 2 || len(sets[j]) < 2 {
				continue
			}
			common := 0
			for t := range sets[i] {
				if sets[j][t] {
					common++
				}
			}
			if common == 0 {
				continue
			}
			s := float64(common) / (math.Log(float64(len(sets[i]))) + math.Log(float64(len(sets[j]))))
			w[i][j], w[j][i] = s, s
			out[i] += s
			out[j] += s
		}
	}
	const d = 0.85
	score := make([]float64, n)
	for i := range score {
		score[i] = 1
	}
	for iter := 0; iter < 50; iter++ {
		next := make([]float64, n)
		var delta float64
		for i := 0; i < n; i++ {
			sum := 0.0
			for j := 0; j < n; j++ {
				if w[j][i] > 0 && out[j] > 0 {
					sum += w[j][i] / out[j] * score[j]
				}
			}
			next[i] = (1 - d) + d*sum
			delta += math.Abs(next[i] - score[i])
		}
		score = next
		if delta < 1e-6 {
			break
		}
	}
	ranked := make([]RankedSentence, n)
	for i := range sentences {
		ranked[i] = RankedSentence{i, sentences[i], score[i]}
	}
	return ranked
}

// Summarize membuat ringkasan maksimal maxChars huruf dari kalimat-kalimat terpenting.
func Summarize(text string, maxSentences, maxChars int) string {
	sents := Sentences(text)
	if len(sents) == 0 {
		return ""
	}
	ranked := TextRank(sents)
	sort.SliceStable(ranked, func(i, j int) bool {
		if math.Abs(ranked[i].Score-ranked[j].Score) > 1e-9 {
			return ranked[i].Score > ranked[j].Score
		}
		return ranked[i].Index < ranked[j].Index // seimbang: kalimat awal (lead berita) didahulukan
	})
	var picked []RankedSentence
	total := 0
	for _, r := range ranked {
		l := len([]rune(r.Text))
		if len(picked) >= maxSentences {
			break
		}
		if total+l > maxChars && len(picked) > 0 {
			continue
		}
		picked = append(picked, r)
		total += l + 1
	}
	sort.Slice(picked, func(i, j int) bool { return picked[i].Index < picked[j].Index })
	parts := make([]string, len(picked))
	for i, p := range picked {
		parts[i] = p.Text
	}
	return truncateWords(strings.Join(parts, " "), maxChars)
}

func truncateWords(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := string(r[:max-1])
	if i := strings.LastIndex(cut, " "); i > max/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:") + "…"
}
