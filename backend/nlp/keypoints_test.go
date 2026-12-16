package nlp

import (
	"strings"
	"testing"
)

func TestIntiBerita(t *testing.T) {
	text := strings.Join([]string{
		"Kegiatan lomba di lapangan desa, Sabtu (21/11/2026).",
		"PURBALINGGA, EDUKATOR -- Dinas Pendidikan Kabupaten Purbalingga meluncurkan program literasi digital untuk seluruh sekolah dasar negeri di wilayah kabupaten.",
		"Program literasi digital ini melibatkan guru, murid, dan orang tua agar kemampuan membaca dan menulis di dunia digital semakin kuat.",
		"Kepala Dinas Pendidikan mengatakan program literasi digital menjadi prioritas karena murid sekolah dasar sudah akrab dengan gawai sejak kecil.",
		"Baca juga: Sekolah di Purbalingga Raih Penghargaan Literasi Tingkat Provinsi Tahun Ini.",
		"Setiap sekolah dasar akan mendapat pendampingan dari fasilitator literasi digital selama satu semester penuh tahun ini.",
		"Guru juga dilatih membuat bahan ajar digital yang menarik sehingga murid lebih semangat membaca di kelas maupun di rumah.",
		"Orang tua diharapkan ikut mendampingi anak ketika menggunakan gawai agar literasi digital berjalan seimbang dengan pendidikan karakter.",
		"Program literasi digital ini ditargetkan menjangkau lebih dari dua ratus sekolah dasar negeri pada akhir tahun depan.",
		"Dinas juga menyiapkan lomba menulis cerita pendek digital bagi murid sekolah dasar untuk memotivasi semangat berkarya.",
		"Hasil karya murid terbaik akan diterbitkan dalam bentuk buku elektronik yang dapat dibaca seluruh masyarakat secara gratis.",
	}, "\n")
	kp := KeyPoints(text, 3)
	if len(kp) < 2 || len(kp) > 3 {
		t.Fatalf("jumlah poin %d, mau 2–3: %v", len(kp), kp)
	}
	for _, p := range kp {
		low := strings.ToLower(p)
		if strings.HasPrefix(low, "baca juga") || strings.Contains(p, "EDUKATOR --") || strings.Contains(p, "(21/11/2026)") {
			t.Errorf("poin tak layak terpilih: %q", p)
		}
	}
	// urutan tetap mengikuti urutan di teks
	last := -1
	for _, p := range kp {
		i := strings.Index(text, p)
		if i < last {
			t.Errorf("urutan poin tidak sesuai teks")
		}
		last = i
	}
	// berita pendek → tanpa ringkasan
	if KeyPoints("Berita singkat. Hanya dua kalimat saja di sini.", 3) != nil {
		t.Error("berita pendek seharusnya tanpa poin")
	}
}

func TestTeksPolosTanpaKeteranganFoto(t *testing.T) {
	got := PlainText(`<p>Isi satu.</p><figure><img src="a.jpg"><figcaption>Ucapan untuk <em>pemenang</em>.</figcaption></figure><p>Isi dua.</p>`)
	if got != "Isi satu.\nIsi dua." {
		t.Errorf("keterangan foto masih ikut: %q", got)
	}
}

func TestPecahKalimatSingkatan(t *testing.T) {
	got := Sentences(`Kombes Pol. Petrus P. Silalahi menyebut acara dihadiri Plt. Rektor Unsoed dan Dr. Budi Santoso dari Jl. Gatot Subroto No. 5 Purwokerto. Sambutan disampaikan H. Ahmad selaku ketua panitia acara. 2.800 siswa ikut serta dalam kegiatan tahunan tersebut.`)
	want := []string{
		"Kombes Pol. Petrus P. Silalahi menyebut acara dihadiri Plt. Rektor Unsoed dan Dr. Budi Santoso dari Jl. Gatot Subroto No. 5 Purwokerto.",
		"Sambutan disampaikan H. Ahmad selaku ketua panitia acara.",
		"2.800 siswa ikut serta dalam kegiatan tahunan tersebut.",
	}
	if len(got) != len(want) {
		t.Fatalf("mau %d kalimat, dapat %d: %q", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("kalimat %d:\n dapat %q\n mau   %q", i, got[i], want[i])
		}
	}
}
