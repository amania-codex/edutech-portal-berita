package nlp

import (
	"html"
	"regexp"
	"strings"
	"unicode"
)

// Kata umum Bahasa Indonesia (dan beberapa kata khas berita) yang tidak membedakan topik
var stopwords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`ada adalah adanya agar akan akhir akhirnya aku anda antara apa apabila apakah atas atau
		bagai bagaimana bagi bahkan bahwa baik banyak baru bawah beberapa begini begitu belum benar berada berbagai
		berikut beserta besar bila bisa boleh bukan cara cukup dalam dan dapat dari daripada demikian dengan depan di dia
		diri dua harus hingga ia ialah ini itu jadi jangan jika juga jumlah kali kami kamu kan karena kata ke kecil kedua
		kembali kemudian kepada ketika kini kita lagi lain lalu lama lebih maka mana masih masing melalui memang menjadi
		menurut mereka merupakan mulai mungkin namun oleh pada padahal paling para pernah pertama pula pun saat saja
		salah sama sambil sampai sangat satu saya sebab sebagai sebagian sebelum sebuah secara sedang sehingga sejak
		seluruh semua sendiri seorang seperti sering serta setelah setiap sudah supaya tak tanpa tapi telah tentang
		tersebut tetap tetapi tiga tidak tiap untuk waktu yaitu yakni yang hal tahun hari bulan pukul tanggal minggu
		senin selasa rabu kamis jumat sabtu januari februari maret april mei juni juli agustus september oktober november
		desember edukator kata ujar ungkap jelas menyampaikan mengatakan disampaikan dikatakan foto kegiatan acara
		pihak kami beliau juga sudah akan lebih bersama dalam serta melalui sangat dilakukan diharapkan berharap
		mengikuti diikuti hadir dihadiri yaitu antara lain berbagai sejumlah sekitar hanya masih belum agar oleh dirinya`) {
		m[w] = true
	}
	return m
}()

// IsStopword — kata umum yang dibuang dari indeks.
func IsStopword(w string) bool { return stopwords[w] }

// Words memecah teks menjadi kata huruf kecil (huruf & angka), tanpa membuang apa pun.
func Words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func allDigits(w string) bool {
	for _, r := range w {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// Terms: kata penting yang sudah di-stem (min. 3 huruf, bukan angka murni, bukan kata umum).
func Terms(text string) []string {
	words := Words(text)
	out := words[:0]
	for _, w := range words {
		if len([]rune(w)) < 3 || stopwords[w] || allDigits(w) {
			continue
		}
		out = append(out, Stem(w))
	}
	return out
}

var (
	tagRe   = regexp.MustCompile(`(?s)<(script|style)[^>]*>.*?</(script|style)>|<[^>]+>`)
	capRe   = regexp.MustCompile(`(?is)<figcaption[^>]*>.*?</figcaption>`)
	blockRe = regexp.MustCompile(`(?i)</(p|div|h[1-6]|li|blockquote|tr)>|<br\s*/?>`)
	spaceRe = regexp.MustCompile(`[ \t\r\f\v]+`)
)

// PlainText mengubah HTML isi berita menjadi teks biasa; akhir paragraf menjadi baris baru.
// Keterangan foto (figcaption) bukan isi berita, jadi tidak ikut.
func PlainText(htmlText string) string {
	s := blockRe.ReplaceAllString(capRe.ReplaceAllString(htmlText, "\n"), "\n")
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = spaceRe.ReplaceAllString(s, " ")
	lines := strings.Split(s, "\n")
	out := lines[:0]
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
