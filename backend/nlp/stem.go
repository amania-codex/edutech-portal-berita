// Package nlp berisi algoritma pengolahan teks & pengambilan keputusan yang dipakai portal:
// stemming Bahasa Indonesia, pencarian BM25, Naive Bayes, TextRank, dan Thompson Sampling.
// Semuanya murni Go tanpa pustaka luar, agar mudah diuji dan dijelaskan.
package nlp

import (
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
)

// ---------- Stemming Bahasa Indonesia ----------
//
// Algoritma Tala (2003), "A Study of Stemming Effects on Information Retrieval in Bahasa Indonesia":
// stemmer berbasis aturan (adaptasi Porter) yang tidak butuh kamus kata dasar.
//
//	1. buang partikel        : -kah -lah -tah -pun
//	2. buang kata ganti milik : -ku -mu -nya
//	3. buang awalan tingkat 1 : meng- meny- men- mem- me- peng- peny- pen- pem- di- ter- ke-
//	4. buang awalan tingkat 2 : ber- be- per- pe-
//	5. buang akhiran          : -kan -an -i
//
// Setiap langkah hanya dilakukan bila sisa kata masih punya minimal 2 suku kata, sehingga kata
// pendek seperti "makan", "ikan", "tanya" tidak rusak. Kata yang sering salah potong
// (mis. "berita", "sekolah") dilindungi. Untuk pencarian yang penting adalah konsisten:
// "pendidikan", "mendidik", dan "pendidik" sama-sama menjadi "didik".

// Kata dasar yang huruf awal/akhirnya mirip imbuhan, sehingga tidak boleh dipotong.
var protectedRoots = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`berita beranda beras berat berkas berlian berkah bersih beruang
		sekolah masalah jumlah salah istilah allah nikah langkah sedekah nafkah perintah pemerintah
		keluarga kelompok kelas kepala kereta kertas kemeja kecap keju kelapa kenari keris
		terminal teras teratai pesan petani peta perak pena pensil pentas penting pantai sampai
		ramai santai badai pakai bantai capai damai lantai tupai pandai kedai dinamika matematika
		pertama perdana permata periode persen pemilu manusia teknologi industri ekonomi energi
		strategi kategori informasi edukasi literasi prestasi organisasi akreditasi kompetisi
		lokasi aplikasi digital nasional internasional regional universitas fakultas kualitas
		menteri diskusi direktur dinas dinamis diploma distribusi disiplin dimensi digitalisasi
		terapi teori tema tempat tengah tenaga terang kemah kerja mendung`) {
		m[w] = true
	}
	return m
}()

// Awal kata yang tidak boleh dibuang awalannya (kata turunan dari kata dasar yang dilindungi).
var protectedStarts = []string{"berita", "beranda", "sekolah", "perintah", "pemerintah", "keluarga", "kelompok", "kelas",
	"teknologi", "manusia", "menteri", "diskusi", "direktur", "disiplin", "distribusi", "digital"}

var (
	stemCache  sync.Map
	stemCached atomic.Int64
)

// stemCacheMax membatasi cache: kosakata arsip ±100 ribu kata; kata acak dari pencarian tidak boleh
// membuat memori terus bertambah.
const stemCacheMax = 300_000

func isVowel(r byte) bool { return r == 'a' || r == 'e' || r == 'i' || r == 'o' || r == 'u' }

// syllables menghitung huruf vokal (perkiraan jumlah suku kata: "ma-in" = 2).
func syllables(w string) int {
	n := 0
	for i := 0; i < len(w); i++ {
		if isVowel(w[i]) {
			n++
		}
	}
	return n
}

// ok: sisa kata cukup panjang untuk dianggap kata dasar.
func ok(w string) bool { return len(w) >= 3 && syllables(w) >= 2 }

func protected(w string) bool {
	if protectedRoots[w] {
		return true
	}
	for _, p := range protectedStarts {
		if strings.HasPrefix(w, p) {
			return true
		}
	}
	return false
}

func asciiLower(w string) bool {
	for _, r := range w {
		if r > unicode.MaxASCII || !unicode.IsLower(r) {
			return false
		}
	}
	return true
}

// Stem mengembalikan bentuk dasar sebuah kata (huruf kecil). Kata selain huruf a–z dibiarkan.
func Stem(word string) string {
	if len(word) < 5 || !asciiLower(word) || protectedRoots[word] {
		return word
	}
	if s, found := stemCache.Load(word); found {
		return s.(string)
	}
	// Salin dulu: string dari permintaan (mis. c.Query di Fiber) menunjuk ke buffer yang dipakai ulang
	// setelah permintaan selesai. Tanpa salinan, kunci cache ikut berubah → stem keliru dan map rusak (panic).
	word = strings.Clone(word)
	s := stem(word)
	if stemCached.Load() < stemCacheMax {
		if _, loaded := stemCache.LoadOrStore(word, s); !loaded {
			stemCached.Add(1)
		}
	}
	return s
}

func stem(w string) string {
	// 1. partikel
	for _, suf := range []string{"kah", "lah", "tah", "pun"} {
		if strings.HasSuffix(w, suf) && ok(w[:len(w)-len(suf)]) && !protected(w) {
			w = w[:len(w)-len(suf)]
			break
		}
	}
	// 2. kata ganti milik
	for _, suf := range []string{"nya", "ku", "mu"} {
		if strings.HasSuffix(w, suf) && ok(w[:len(w)-len(suf)]) && !protected(w) {
			w = w[:len(w)-len(suf)]
			break
		}
	}
	if protectedRoots[w] {
		return w
	}
	// 3–4. awalan
	prefix := ""
	if w2, p := firstPrefix(w); p != "" {
		w, prefix = w2, p
	}
	if protectedRoots[w] {
		return w
	}
	if w2, p := secondPrefix(w); p != "" {
		w = w2
		if prefix == "" {
			prefix = p
		}
	}
	if protectedRoots[w] {
		return w
	}
	// 5. akhiran. Kata benda pe-/per-/ke-…-an hanya berakhiran -an ("pendidikan" → "didik", bukan "didi");
	// kombinasi yang tidak lazim (ber-…-i, ke-…-i, ke-…-kan) dilewati.
	suffixes := []string{"kan", "an", "i"}
	if strings.HasPrefix(prefix, "pe") || prefix == "ke" {
		suffixes = []string{"an"}
	}
	for _, suf := range suffixes {
		if !strings.HasSuffix(w, suf) {
			continue
		}
		base := w[:len(w)-len(suf)]
		if !ok(base) {
			continue
		}
		if suf == "i" && (strings.HasSuffix(base, "a") || prefix == "ber" || prefix == "ke") {
			continue // "pantai", "sampai": -ai bukan akhiran
		}
		if suf == "kan" && prefix == "ke" {
			continue
		}
		w = base
		break
	}
	return w
}

func firstPrefix(w string) (string, string) {
	if protected(w) {
		return w, ""
	}
	type rule struct {
		p    string
		repl func(rest string) string
	}
	vowelThen := func(ch string) func(string) string {
		return func(rest string) string {
			if rest != "" && isVowel(rest[0]) {
				return ch + rest
			}
			return rest
		}
	}
	rules := []rule{
		{"meng", nil}, {"meny", func(r string) string { return "s" + r }}, {"men", vowelThen("t")}, {"mem", vowelThen("p")}, {"me", nil},
		{"peng", nil}, {"peny", func(r string) string { return "s" + r }}, {"pen", vowelThen("t")}, {"pem", vowelThen("p")},
		{"di", nil}, {"ter", nil}, {"ke", nil},
	}
	for _, r := range rules {
		if !strings.HasPrefix(w, r.p) {
			continue
		}
		rest := w[len(r.p):]
		if r.repl != nil {
			rest = r.repl(rest)
		}
		if ok(rest) {
			return rest, r.p
		}
		return w, ""
	}
	return w, ""
}

func secondPrefix(w string) (string, string) {
	if protected(w) {
		return w, ""
	}
	// "belajar"/"pelajar" → "ajar"
	for _, p := range []string{"belajar", "pelajar"} {
		if strings.HasPrefix(w, p) {
			return w[3:], p[:2]
		}
	}
	for _, p := range []string{"ber", "per"} {
		if strings.HasPrefix(w, p) && ok(w[len(p):]) {
			return w[len(p):], p
		}
	}
	// be-/pe- hanya sebelum konsonan ("bekerja", "pekerja", "pelatih")
	for _, p := range []string{"be", "pe"} {
		if strings.HasPrefix(w, p) && len(w) > 2 && !isVowel(w[2]) && w[2] != 'r' && ok(w[2:]) {
			return w[2:], p
		}
	}
	return w, ""
}
