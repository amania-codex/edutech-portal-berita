package nlp

import (
	"compress/gzip"
	"encoding/json"
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// Fiber: string dari c.Query menunjuk ke buffer yang dipakai ulang permintaan berikutnya.
// Cache stem tidak boleh ikut berubah ketika isi buffer itu berubah.
func TestStemSalinanKunci(t *testing.T) {
	buf := []byte("pelatihanku")
	word := unsafe.String(&buf[0], len(buf)) // seperti string tanpa salinan dari Fiber
	if got := Stem(word); got != "latih" {
		t.Fatalf("Stem(pelatihanku) = %q", got)
	}
	copy(buf, "perbaikannx") // permintaan berikutnya menimpa buffer
	stemCache.Range(func(k, v any) bool {
		if want := stem(k.(string)); want != v.(string) {
			t.Fatalf("cache rusak setelah buffer berubah: %q → %q (seharusnya %q)", k, v, want)
		}
		return true
	})
	if got := Stem("pelatihanku"); got != "latih" {
		t.Fatalf("Stem(pelatihanku) setelah buffer berubah = %q", got)
	}
}

func TestStem(t *testing.T) {
	cases := map[string]string{
		"pendidikan": "didik", "mendidik": "didik", "pendidik": "didik",
		"pembelajaran": "ajar", "mengajar": "ajar", "pelajaran": "ajar", "mempelajari": "ajar", "diajarkan": "ajar",
		"menulis": "tulis", "penulis": "tulis", "membaca": "baca", "menyapu": "sapu", "penyakit": "sakit",
		"kesehatan": "sehat", "keberhasilan": "hasil", "kecamatan": "camat", "pertanian": "tani",
		"perpustakaan": "pustaka", "meningkatkan": "tingkat", "peningkatan": "tingkat", "pemilihan": "pilih",
		"bukunya": "buku", "bekerja": "kerja", "pekerjaan": "kerja", "bermain": "main", "permainan": "main",
		"terbaik": "baik", "menempatkan": "tempat", "kementerian": "menteri",
		// tidak boleh rusak
		"berita": "berita", "pemberitaan": "berita", "sekolah": "sekolah", "makan": "makan", "pantai": "pantai",
		"tanya": "tanya", "purbalingga": "purbalingga", "pemerintah": "pemerintah", "pemerintahan": "pemerintah",
		"keluarga": "keluarga", "jalan": "jalan", "sampai": "sampai",
	}
	for in, want := range cases {
		if got := Stem(in); got != want {
			t.Errorf("Stem(%q) = %q, ingin %q", in, got, want)
		}
	}
}

func TestLevenshtein(t *testing.T) {
	if d := Levenshtein("pendidkan", "pendidikan", 2); d != 1 {
		t.Fatalf("jarak = %d", d)
	}
	if d := Levenshtein("kitten", "sitting", 5); d != 3 {
		t.Fatalf("jarak = %d", d)
	}
	if d := Levenshtein("abc", "xyzxyz", 2); d != 3 {
		t.Fatalf("harus berhenti di max+1, dapat %d", d)
	}
}

func searchDocs() []SearchDoc {
	return []SearchDoc{
		{ID: 1, Title: "Pendidikan karakter di sekolah dasar", Tags: "pendidikan", Text: "Guru mendidik siswa agar disiplin."},
		{ID: 2, Title: "Lomba pramuka penggalang", Tags: "pramuka", Text: "Pramuka Purbalingga mengikuti lomba di kwarcab. Pendidikan kepramukaan disebut."},
		{ID: 3, Title: "Gerhana bulan total", Tags: "astronomi", Text: "Gerhana dapat diamati dari Purbalingga."},
		{ID: 4, Title: "Beasiswa mahasiswa berprestasi", Tags: "beasiswa, kampus", Text: "Pendaftaran beasiswa dibuka untuk mahasiswa."},
	}
}

func TestBM25(t *testing.T) {
	idx := BuildSearchIndex(searchDocs())
	// stemming: "mendidik" menemukan berita "pendidikan"; judul berbobot lebih tinggi daripada isi
	r := idx.Search("mendidik", 10)
	if len(r.IDs) < 2 || r.IDs[0] != 1 {
		t.Fatalf("mendidik → %v, ingin berita 1 paling atas", r.IDs)
	}
	// dua kata: berita harus memuat keduanya
	r = idx.Search("gerhana purbalingga", 10)
	if len(r.IDs) != 1 || r.IDs[0] != 3 {
		t.Fatalf("gerhana purbalingga → %v", r.IDs)
	}
	// salah ketik dikoreksi
	r = idx.Search("beasiswaa", 10)
	if len(r.IDs) != 1 || r.IDs[0] != 4 || r.Corrected != "beasiswa" {
		t.Fatalf("beasiswaa → %v koreksi %q", r.IDs, r.Corrected)
	}
	// awalan kata yang sedang diketik
	if r = idx.Search("pramu", 10); len(r.IDs) == 0 || r.IDs[0] != 2 || r.Corrected != "pramuka" {
		t.Fatalf("pramu → %v koreksi %q", r.IDs, r.Corrected)
	}
	if r = idx.Search("zzzzzz", 10); len(r.IDs) != 0 {
		t.Fatalf("kata asing harus kosong: %v", r.IDs)
	}
}

func TestNaiveBayesSentimen(t *testing.T) {
	model := TrainNaiveBayes(SentimentSeed)
	cases := map[string]string{
		"Terima kasih, beritanya sangat bermanfaat":   "positive",
		"Programnya bagus, semoga sukses":             "positive",
		"Beritanya tidak bermanfaat dan mengecewakan": "negative",
		"Ini hoaks, datanya tidak benar":              "negative",
		"Kapan pendaftarannya dibuka ya":              "neutral",
	}
	for text, want := range cases {
		if got := model.Best(SentimentFeatures(text)); got.Label != want {
			t.Errorf("%q → %s (%.2f), ingin %s", text, got.Label, got.Prob, want)
		}
	}
	// "tidak bagus" berbeda dari "bagus"
	if f := strings.Join(SentimentFeatures("tidak bagus"), " "); !strings.Contains(f, "tidak_bagus") {
		t.Fatalf("negasi tidak digabung: %s", f)
	}
	ev := CrossValidate(SentimentSeed, 5)
	t.Logf("sentimen: %s, %d data, akurasi %.1f%%, macro-F1 %.2f", ev.Method, ev.Samples, ev.Accuracy*100, ev.MacroF1)
	if ev.Accuracy < 0.6 {
		t.Fatalf("akurasi terlalu rendah: %.2f", ev.Accuracy)
	}
}

func TestEvaluasi(t *testing.T) {
	ev := EvaluateFunc("uji", []Example{{Label: "a"}, {Label: "a"}, {Label: "b"}, {Label: "b"}}, func(e Example) string { return "a" })
	if ev.Accuracy != 0.5 || ev.Precision["a"] != 0.5 || ev.Recall["a"] != 1 || ev.Recall["b"] != 0 || ev.Confusion["b"]["a"] != 2 {
		t.Fatalf("evaluasi salah: %+v", ev)
	}
}

func TestTextRank(t *testing.T) {
	text := "Dinas Pendidikan Purbalingga membuka pendaftaran beasiswa untuk siswa berprestasi. " +
		"Cuaca hari itu cerah dan banyak orang berolahraga di alun-alun kota. " +
		"Beasiswa diberikan kepada siswa berprestasi dari keluarga kurang mampu di Purbalingga. " +
		"Pendaftaran beasiswa siswa dibuka hingga akhir bulan melalui Dinas Pendidikan."
	s := Summarize(text, 2, 300)
	if strings.Contains(s, "Cuaca") || !strings.Contains(s, "beasiswa") {
		t.Fatalf("ringkasan memilih kalimat yang salah: %q", s)
	}
	if got := Summarize(strings.Repeat("Kalimat panjang tentang pendidikan dan sekolah. ", 30), 3, 120); len([]rune(got)) > 120 {
		t.Fatalf("ringkasan melebihi batas: %d", len([]rune(got)))
	}
}

func TestThompson(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	arms := []Arm{{ID: 1, Views: 1000, Clicks: 80}, {ID: 2, Views: 1000, Clicks: 10}, {ID: 3}}
	first := map[uint]int{}
	for i := 0; i < 2000; i++ {
		first[ThompsonOrder(arms, rng)[0]]++
	}
	// poster terbaik paling sering di depan; poster baru (tanpa data) tetap kebagian; poster buruk jarang
	if first[1] < first[3] || first[3] == 0 || first[2] > first[3] {
		t.Fatalf("urutan pertama: %v", first)
	}
	chance := ChanceBest(arms[:2], 2000, rng)
	if chance[1] < 0.99 {
		t.Fatalf("peluang terbaik poster 1 = %.3f", chance[1])
	}
	// rata-rata sampel Beta(3, 7) ≈ 0,3
	var sum float64
	for i := 0; i < 20000; i++ {
		sum += SampleBeta(rng, 3, 7)
	}
	if m := sum / 20000; m < 0.29 || m > 0.31 {
		t.Fatalf("rata-rata Beta(3,7) = %.3f", m)
	}
}

// Uji dengan arsip asli: kualitas pencarian & akurasi saran kategori.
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
		Articles []struct{ Title, Tags, Category, Content, Slug string } `json:"articles"`
	}
	if err := json.NewDecoder(zr).Decode(&seed); err != nil {
		t.Fatal(err)
	}
	docs := make([]SearchDoc, len(seed.Articles))
	var train, test []Example
	for i, a := range seed.Articles {
		text := PlainText(a.Content)
		docs[i] = SearchDoc{ID: uint(i + 1), Title: a.Title, Tags: a.Tags, Text: text}
		ex := Example{Features: Terms(a.Title + " " + a.Title + " " + a.Tags + " " + text), Label: a.Category}
		if i%5 == 0 {
			test = append(test, ex)
		} else {
			train = append(train, ex)
		}
	}
	start := time.Now()
	idx := BuildSearchIndex(docs)
	built := time.Since(start)
	nDocs, nTerms := idx.Size()
	start = time.Now()
	r := idx.Search("pendidkan purbalingga", 20)
	took := time.Since(start)
	t.Logf("indeks %d berita, %d kata, dibangun %s; cari %s → %d hasil, koreksi %q", nDocs, nTerms, built.Round(time.Millisecond), took.Round(time.Microsecond), len(r.IDs), r.Corrected)
	if built > 20*time.Second || took > 500*time.Millisecond {
		t.Fatalf("terlalu lambat")
	}
	if r.Corrected != "pendidikan purbalingga" || len(r.IDs) == 0 {
		t.Fatalf("koreksi = %q, hasil %d", r.Corrected, len(r.IDs))
	}
	ev := Holdout(train, test)
	t.Logf("kategori: %d latih / %d uji, %d kelas, akurasi %.1f%%, macro-F1 %.2f", len(train), len(test), len(ev.Labels), ev.Accuracy*100, ev.MacroF1)
}

func TestKoreksiKataJarang(t *testing.T) {
	docs := []SearchDoc{{ID: 1, Title: "Pramu bakti"}}
	for i := 2; i < 40; i++ {
		docs = append(docs, SearchDoc{ID: uint(i), Title: "Lomba pramuka penggalang"})
	}
	idx := BuildSearchIndex(docs)
	// "pramu" hanya ada sekali, "pramuka" 38 kali → dilengkapi
	if r := idx.Search("pramu", 50); r.Corrected != "pramuka" || len(r.IDs) != 38 {
		t.Fatalf("pramu → koreksi %q, %d hasil", r.Corrected, len(r.IDs))
	}
	// kata yang sudah umum tidak diubah
	if r := idx.Search("pramuka", 50); r.Corrected != "" {
		t.Fatalf("pramuka tidak boleh dikoreksi: %q", r.Corrected)
	}
}
