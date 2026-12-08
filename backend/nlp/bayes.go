package nlp

import (
	"math"
	"math/rand"
	"sort"
)

// ---------- Multinomial Naive Bayes ----------
//
// P(kelas | dokumen) ∝ P(kelas) · Π P(kata | kelas)
// P(kata | kelas)    = (jumlah kata di kelas + 1) / (total kata di kelas + |kosakata|)   ← Laplace smoothing
//
// Dihitung dalam logaritma agar tidak underflow, lalu dinormalkan (log-sum-exp) menjadi peluang 0..1.
// Dipakai untuk sentimen komentar dan saran kategori berita.

// Example — satu data latih: daftar fitur (kata) dan labelnya.
type Example struct {
	Features []string
	Label    string
	Text     string // teks asli (opsional; untuk membandingkan dengan metode lain)
}

// NaiveBayes — model yang sudah dilatih. Hanya dibaca setelah Train.
type NaiveBayes struct {
	Labels     []string
	prior      map[string]float64        // log P(kelas)
	wordCount  map[string]map[string]int // kelas → kata → jumlah
	totalWords map[string]int
	vocab      map[string]bool
	Docs       int
}

// TrainNaiveBayes melatih model dari contoh berlabel.
func TrainNaiveBayes(data []Example) *NaiveBayes {
	nb := &NaiveBayes{prior: map[string]float64{}, wordCount: map[string]map[string]int{}, totalWords: map[string]int{}, vocab: map[string]bool{}, Docs: len(data)}
	docs := map[string]int{}
	for _, ex := range data {
		docs[ex.Label]++
		wc := nb.wordCount[ex.Label]
		if wc == nil {
			wc = map[string]int{}
			nb.wordCount[ex.Label] = wc
		}
		for _, f := range ex.Features {
			wc[f]++
			nb.totalWords[ex.Label]++
			nb.vocab[f] = true
		}
	}
	for label, n := range docs {
		nb.Labels = append(nb.Labels, label)
		nb.prior[label] = math.Log(float64(n) / float64(len(data)))
	}
	sort.Strings(nb.Labels)
	return nb
}

// Prediction — kelas beserta peluangnya.
type Prediction struct {
	Label string  `json:"label"`
	Prob  float64 `json:"prob"`
}

// Predict mengembalikan semua kelas terurut dari peluang terbesar.
func (nb *NaiveBayes) Predict(features []string) []Prediction {
	if nb == nil || len(nb.Labels) == 0 {
		return nil
	}
	v := float64(len(nb.vocab))
	logs := make([]float64, len(nb.Labels))
	maxLog := math.Inf(-1)
	for i, label := range nb.Labels {
		lp := nb.prior[label]
		wc, total := nb.wordCount[label], float64(nb.totalWords[label])
		for _, f := range features {
			if !nb.vocab[f] {
				continue // kata yang belum pernah dilihat tidak memberi petunjuk
			}
			lp += math.Log((float64(wc[f]) + 1) / (total + v))
		}
		logs[i] = lp
		if lp > maxLog {
			maxLog = lp
		}
	}
	var sum float64
	for _, lp := range logs {
		sum += math.Exp(lp - maxLog)
	}
	out := make([]Prediction, len(nb.Labels))
	for i, label := range nb.Labels {
		out[i] = Prediction{label, math.Exp(logs[i]-maxLog) / sum}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Prob > out[j].Prob })
	return out
}

// Best — kelas dengan peluang tertinggi.
func (nb *NaiveBayes) Best(features []string) Prediction {
	if p := nb.Predict(features); len(p) > 0 {
		return p[0]
	}
	return Prediction{}
}

// ---------- Evaluasi ----------

// Evaluation — hasil uji model pada data yang tidak dipakai untuk melatih.
type Evaluation struct {
	Method    string  `json:"method"`
	Samples   int     `json:"samples"`
	Correct   int     `json:"correct"`
	Accuracy  float64 `json:"accuracy"` // 0..1
	Top3      float64 `json:"top3"`     // label asli ada di 3 tebakan teratas (0..1)
	top3Hits  int
	Labels    []string                  `json:"labels"`
	Confusion map[string]map[string]int `json:"confusion"` // label asli → tebakan → jumlah
	Precision map[string]float64        `json:"precision"`
	Recall    map[string]float64        `json:"recall"`
	F1        map[string]float64        `json:"f1"`
	MacroF1   float64                   `json:"macroF1"`
}

func newEvaluation(method string) *Evaluation {
	return &Evaluation{Method: method, Confusion: map[string]map[string]int{}, Precision: map[string]float64{}, Recall: map[string]float64{}, F1: map[string]float64{}}
}

// Add mencatat satu tebakan.
func (e *Evaluation) Add(actual, predicted string) {
	if e.Confusion[actual] == nil {
		e.Confusion[actual] = map[string]int{}
	}
	e.Confusion[actual][predicted]++
	e.Samples++
	if actual == predicted {
		e.Correct++
	}
}

// Finish menghitung akurasi, presisi, recall, dan F1 per kelas.
func (e *Evaluation) Finish() *Evaluation {
	set := map[string]bool{}
	for a, row := range e.Confusion {
		set[a] = true
		for p := range row {
			set[p] = true
		}
	}
	e.Labels = e.Labels[:0]
	for l := range set {
		e.Labels = append(e.Labels, l)
	}
	sort.Strings(e.Labels)
	if e.Samples > 0 {
		e.Accuracy = float64(e.Correct) / float64(e.Samples)
		e.Top3 = float64(e.top3Hits) / float64(e.Samples)
	}
	var f1sum float64
	for _, l := range e.Labels {
		tp := e.Confusion[l][l]
		var predicted, actual int
		for a, row := range e.Confusion {
			predicted += row[l]
			if a == l {
				for _, n := range row {
					actual += n
				}
			}
		}
		if predicted > 0 {
			e.Precision[l] = float64(tp) / float64(predicted)
		}
		if actual > 0 {
			e.Recall[l] = float64(tp) / float64(actual)
		}
		if p, r := e.Precision[l], e.Recall[l]; p+r > 0 {
			e.F1[l] = 2 * p * r / (p + r)
		}
		f1sum += e.F1[l]
	}
	if len(e.Labels) > 0 {
		e.MacroF1 = f1sum / float64(len(e.Labels))
	}
	return e
}

// CrossValidate — validasi silang k-lipat: data diacak (benih tetap agar hasil konsisten), dibagi k bagian;
// tiap bagian bergiliran menjadi data uji sementara sisanya data latih.
func CrossValidate(data []Example, k int) *Evaluation {
	ev := newEvaluation("validasi silang " + itoa(k) + "-lipat")
	if len(data) < k || k < 2 {
		return ev.Finish()
	}
	order := rand.New(rand.NewSource(42)).Perm(len(data))
	for fold := 0; fold < k; fold++ {
		var train, test []Example
		for i, j := range order {
			if i%k == fold {
				test = append(test, data[j])
			} else {
				train = append(train, data[j])
			}
		}
		model := TrainNaiveBayes(train)
		for _, ex := range test {
			ev.addRanked(ex.Label, model.Predict(ex.Features))
		}
	}
	return ev.Finish()
}

func (e *Evaluation) addRanked(actual string, preds []Prediction) {
	best := ""
	if len(preds) > 0 {
		best = preds[0].Label
	}
	e.Add(actual, best)
	for i := 0; i < 3 && i < len(preds); i++ {
		if preds[i].Label == actual {
			e.top3Hits++
			break
		}
	}
}

// Holdout — uji dengan data uji terpisah (mis. 20% data).
func Holdout(train, test []Example) *Evaluation {
	ev := newEvaluation("data uji terpisah")
	model := TrainNaiveBayes(train)
	for _, ex := range test {
		ev.addRanked(ex.Label, model.Predict(ex.Features))
	}
	return ev.Finish()
}

// EvaluateFunc menguji fungsi klasifikasi apa pun (mis. metode kamus kata) pada data yang sama, sebagai pembanding.
func EvaluateFunc(method string, data []Example, classify func(Example) string) *Evaluation {
	ev := newEvaluation(method)
	for _, ex := range data {
		got := classify(ex)
		ev.Add(ex.Label, got)
		if got == ex.Label {
			ev.top3Hits++
		}
	}
	return ev.Finish()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// Known — berapa fitur yang pernah dilihat model (0 berarti model tidak punya petunjuk sama sekali).
func (nb *NaiveBayes) Known(features []string) int {
	n := 0
	for _, f := range features {
		if nb.vocab[f] {
			n++
		}
	}
	return n
}

// Vocab — jumlah kata unik yang dikenal model.
func (nb *NaiveBayes) Vocab() int { return len(nb.vocab) }
