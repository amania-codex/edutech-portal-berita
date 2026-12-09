package nlp

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ---------- Skor keterbacaan naskah (bantuan editor) ----------
//
// Rumus keterbacaan bahasa Inggris (Flesch dll.) memakai suku kata dan tidak cocok untuk
// bahasa Indonesia yang kata-katanya panjang karena imbuhan. Skor ini memakai hal yang
// terbukti membuat berita sulit diikuti pembaca layar HP:
//   - kalimat terlalu panjang (rata-rata > 12 kata, dan kalimat > 30 kata)
//   - paragraf terlalu panjang (> 4 kalimat atau > 90 kata)
//   - kata sangat panjang (≥ 14 huruf)
// penalti = 4·max(0, rata-rata − 12) + 150·porsi kalimat panjang + 40·porsi paragraf panjang + 300·porsi kata panjang
// Skor = 100 − penalti, dibatasi 0..100. ≥ 75 mudah dibaca, 55–74 sedang, < 55 sulit.
// Dikalibrasi pada arsip ±2.800 berita: median 80, 10% naskah terpadat di bawah 55.

const (
	longSentenceWords = 30
	longParaSentences = 4
	longParaWords     = 90
	longWordLetters   = 14
)

type Readability struct {
	Score          int      `json:"score"`
	Level          string   `json:"level"` // mudah | sedang | sulit
	Words          int      `json:"words"`
	Sentences      int      `json:"sentences"`
	Paragraphs     int      `json:"paragraphs"`
	AvgSentence    float64  `json:"avgSentence"`    // kata per kalimat
	LongSentences  int      `json:"longSentences"`  // kalimat > 30 kata
	LongParagraphs int      `json:"longParagraphs"` // paragraf > 4 kalimat atau > 90 kata
	Tips           []string `json:"tips"`
	Longest        []string `json:"longest"` // kalimat terpanjang (> 30 kata), dipotong, untuk dicari di naskah
}

// ReadabilityOf menilai teks polos (paragraf dipisah baris baru).
func ReadabilityOf(text string) Readability {
	r := Readability{Tips: []string{}, Longest: []string{}}
	var longWords int
	type sent struct {
		text  string
		words int
	}
	var longest []sent
	for _, para := range strings.Split(text, "\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		var paraWords, paraSents int
		for _, s := range splitSentences(para) {
			s = strings.TrimSpace(s)
			n := len(strings.Fields(s))
			if n == 0 {
				continue
			}
			paraWords += n
			paraSents++
			if n > longSentenceWords {
				r.LongSentences++
				longest = append(longest, sent{s, n})
			}
			for _, w := range Words(s) {
				if utf8.RuneCountInString(w) >= longWordLetters {
					longWords++
				}
			}
		}
		if paraSents == 0 {
			continue
		}
		r.Paragraphs++
		r.Sentences += paraSents
		r.Words += paraWords
		if paraSents > longParaSentences || paraWords > longParaWords {
			r.LongParagraphs++
		}
	}
	if r.Sentences == 0 {
		r.Score, r.Level = 0, "sulit"
		return r
	}
	r.AvgSentence = math.Round(float64(r.Words)/float64(r.Sentences)*10) / 10

	penalty := math.Max(0, r.AvgSentence-12) * 4
	penalty += float64(r.LongSentences) / float64(r.Sentences) * 150
	penalty += float64(r.LongParagraphs) / float64(r.Paragraphs) * 40
	penalty += float64(longWords) / float64(r.Words) * 300
	r.Score = int(math.Round(math.Max(0, math.Min(100, 100-penalty))))
	switch {
	case r.Score >= 75:
		r.Level = "mudah"
	case r.Score >= 55:
		r.Level = "sedang"
	default:
		r.Level = "sulit"
	}

	if r.LongSentences > 0 {
		r.Tips = append(r.Tips, strconv.Itoa(r.LongSentences)+" kalimat lebih dari 30 kata. Pecah menjadi dua kalimat atau lebih.")
	}
	if r.AvgSentence > 18 {
		r.Tips = append(r.Tips, "Rata-rata kalimat "+strings.Replace(strconv.FormatFloat(r.AvgSentence, 'f', 1, 64), ".", ",", 1)+" kata. Idealnya 12–20 kata.")
	}
	if r.LongParagraphs > 0 {
		r.Tips = append(r.Tips, strconv.Itoa(r.LongParagraphs)+" paragraf terlalu panjang. Di layar HP, 2–4 kalimat per paragraf lebih nyaman dibaca.")
	}
	if r.Words < 150 {
		r.Tips = append(r.Tips, "Naskah baru "+strconv.Itoa(r.Words)+" kata. Berita yang lengkap biasanya 250 kata atau lebih.")
	}
	// tiga kalimat terpanjang, urut dari yang terpanjang
	for i := 0; i < len(longest); i++ {
		for j := i + 1; j < len(longest); j++ {
			if longest[j].words > longest[i].words {
				longest[i], longest[j] = longest[j], longest[i]
			}
		}
	}
	seen := map[string]bool{}
	for i := 0; i < len(longest) && len(r.Longest) < 3; i++ {
		if seen[longest[i].text] {
			continue // kalimat yang sama persis cukup ditunjukkan sekali
		}
		seen[longest[i].text] = true
		s := []rune(longest[i].text)
		if len(s) > 90 {
			s = append(s[:87], '…')
		}
		r.Longest = append(r.Longest, string(s))
	}
	return r
}
