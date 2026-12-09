package nlp

import (
	"strings"
	"testing"
)

func TestKeterbacaanNaskahRingkas(t *testing.T) {
	para := "Siswa SD Negeri 1 Kutasari meraih juara lomba pramuka. Mereka berlatih setiap sore. Kepala sekolah bangga dengan hasil itu."
	text := strings.Repeat(para+"\n", 15)
	r := ReadabilityOf(text)
	if r.Level != "mudah" || r.Score < 75 {
		t.Fatalf("naskah ringkas → %d %s", r.Score, r.Level)
	}
	if r.Paragraphs != 15 || r.Sentences != 45 || r.LongSentences != 0 {
		t.Fatalf("hitungan salah: %+v", r)
	}
	if len(r.Tips) != 0 {
		t.Fatalf("naskah ringkas tidak perlu saran: %v", r.Tips)
	}
}

func TestKeterbacaanKalimatPanjang(t *testing.T) {
	long := "Dalam rangka meningkatkan kualitas pendidikan karakter yang berkesinambungan di seluruh satuan pendidikan, " +
		"dinas pendidikan kabupaten bersama para pemangku kepentingan menyelenggarakan rangkaian kegiatan pelatihan " +
		"pengembangan profesionalitas guru yang diikuti oleh ratusan peserta dari berbagai kecamatan selama tiga hari berturut-turut."
	text := strings.Repeat(long+" "+long+" "+long+" "+long+" "+long+"\n", 3)
	r := ReadabilityOf(text)
	if r.Level != "sulit" {
		t.Fatalf("kalimat panjang → %d %s", r.Score, r.Level)
	}
	if r.LongSentences != 15 || r.LongParagraphs != 3 {
		t.Fatalf("hitungan salah: %+v", r)
	}
	// kalimat yang sama persis (diulang 15 kali) cukup ditunjukkan sekali, dipotong ≤ 90 huruf
	if len(r.Longest) != 1 || len([]rune(r.Longest[0])) > 90 {
		t.Fatalf("kalimat terpanjang: %q", r.Longest)
	}
	if len(r.Tips) < 2 {
		t.Fatalf("harus ada saran perbaikan: %v", r.Tips)
	}
}

func TestKeterbacaanKosong(t *testing.T) {
	r := ReadabilityOf("  \n\n ")
	if r.Sentences != 0 || r.Score != 0 || r.Tips == nil || r.Longest == nil {
		t.Fatalf("teks kosong → %+v", r)
	}
}
