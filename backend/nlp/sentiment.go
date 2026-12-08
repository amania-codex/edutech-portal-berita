package nlp

import "strings"

// ---------- Fitur sentimen komentar ----------
//
// Kata di-stem, kata sambung dibuang, dan negasi digabung dengan kata sesudahnya:
// "tidak bagus" → "tidak_bagus", sehingga Naive Bayes bisa membedakannya dari "bagus".
// Ditambah pasangan kata berurutan (bigram) untuk ungkapan seperti "terima kasih".

var negationWords = map[string]bool{"tidak": true, "bukan": true, "kurang": true, "jangan": true, "tak": true, "gak": true, "nggak": true, "ga": true, "enggak": true, "belum": true}

// Kata sambung yang tidak membawa rasa (daftar sengaja kecil: "baik", "benar", "salah" tetap dipakai).
var sentimentStop = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`dan yang di ke dari ini itu untuk dengan pada ada adalah saya aku kami kita kamu anda
		dia mereka akan juga sudah telah dalam atau karena oleh para pun lah kah nya ya yg dgn utk dr pd si sang
		the a an of to in is it this that and or for`) {
		m[w] = true
	}
	return m
}()

// SentimentFeatures mengubah komentar menjadi fitur untuk Naive Bayes.
func SentimentFeatures(text string) []string {
	words := Words(text)
	var uni []string
	for i := 0; i < len(words); i++ {
		w := words[i]
		if negationWords[w] && i+1 < len(words) {
			uni = append(uni, "tidak_"+Stem(words[i+1]))
			i++
			continue
		}
		if sentimentStop[w] || len(w) < 2 {
			continue
		}
		uni = append(uni, Stem(w))
	}
	out := append([]string{}, uni...)
	for i := 0; i+1 < len(uni); i++ {
		out = append(out, uni[i]+"__"+uni[i+1])
	}
	return out
}

// SentimentSeed — data latih awal (contoh komentar berlabel) agar model langsung bisa dipakai
// sebelum admin mengoreksi label komentar. Koreksi admin di Analisis Komentar ditambahkan ke data ini.
var SentimentSeed = func() []Example {
	set := map[string]string{
		"positive": `Beritanya sangat bermanfaat, terima kasih
Informasi yang sangat membantu untuk para guru
Mantap, semoga program ini terus berlanjut
Keren sekali prestasi siswanya, bangga
Terima kasih atas informasinya, sangat jelas
Artikel yang inspiratif dan bermanfaat
Luar biasa, sukses selalu untuk sekolahnya
Bagus sekali kegiatannya, patut dicontoh
Semoga makin maju pendidikan di daerah kita
Selamat untuk para juara, hebat
Sangat menginspirasi anak muda
Penjelasannya lengkap dan mudah dipahami
Program yang bagus, lanjutkan
Saya suka berita seperti ini, edukatif
Terima kasih edutech, beritanya selalu update
Kerennn, semoga sukses terus
Bangga dengan guru guru hebat ini
Bermanfaat sekali buat orang tua murid
Mantul, informasinya lengkap
Salut untuk panitia, acaranya sukses
Berita yang positif dan membangun
Semoga menjadi contoh bagi sekolah lain
Sangat setuju dengan program ini
Wah hebat, prestasi yang membanggakan
Good job, terus berkarya
Liputan yang menarik dan informatif
Senang membaca kabar baik seperti ini
Sukses terus untuk para mahasiswa
Terima kasih sudah berbagi info beasiswa
Program yang sangat berguna untuk masyarakat
Kegiatan yang keren dan bermanfaat
Alhamdulillah, semoga berkah
Sangat puas dengan pelayanannya
Inovasi yang luar biasa dari siswa
Pembahasannya bagus, terima kasih
Semangat terus untuk para pendidik
Info yang sangat ditunggu, terima kasih
Hebat, semoga juara nasional
Berita bagus, sangat informatif
Mantap jiwa, lanjutkan perjuangan`,
		"negative": `Beritanya tidak jelas sumbernya
Sangat mengecewakan, programnya tidak berjalan
Ini hoaks, jangan disebarkan
Kecewa dengan pelayanan sekolahnya
Informasinya salah dan menyesatkan
Tidak bermanfaat sama sekali
Judulnya tidak sesuai isi, clickbait
Payah, sudah berbulan bulan tidak ada perbaikan
Buruk sekali penanganannya
Beritanya tidak berimbang
Saya tidak setuju dengan kebijakan ini
Menyedihkan, fasilitas sekolah rusak dibiarkan
Programnya gagal total
Pembohongan publik, data tidak benar
Tulisannya jelek dan banyak typo
Kebijakan yang merugikan siswa
Tidak suka dengan cara penyampaiannya
Parah, guru honorer tidak diperhatikan
Berita lama diulang ulang terus
Sangat lambat, pendaftaran error terus
Fitnah, tidak sesuai fakta
Kecewa berat dengan hasilnya
Biaya mahal tapi fasilitas buruk
Ini merugikan orang tua murid
Tidak ada gunanya program ini
Sudah lapor tapi tidak ditanggapi
Pelayanannya lambat dan ribet
Penipuan berkedok beasiswa
Berita tidak akurat, tolong dicek lagi
Sayang sekali, acaranya berantakan
Mengecewakan, jadwalnya diundur terus
Sekolahnya kotor dan tidak terawat
Tidak profesional sama sekali
Jelek, tidak sesuai harapan
Kebijakan yang aneh dan membingungkan
Sangat disayangkan terjadi lagi
Kenapa tidak ada tindakan tegas
Memalukan dunia pendidikan
Infonya basi dan tidak berguna
Ngawur, datanya asal asalan`,
		"neutral": `Kapan pendaftarannya dibuka
Lokasinya di mana ya
Apakah ada biaya pendaftaran
Saya dari Purbalingga
Untuk syaratnya apa saja
Acaranya jam berapa
Apakah terbuka untuk umum
Bagaimana cara mendaftarnya
Ada nomor kontak panitia
Info lebih lanjut hubungi siapa
Kegiatan ini diadakan setiap tahun
Saya alumni sekolah ini
Apakah bisa ikut secara online
Batas usia pesertanya berapa
Hari ini ada pengumuman
Pendaftaran lewat website atau datang langsung
Siswa kelas berapa yang boleh ikut
Apakah ada sertifikatnya
Tempatnya di aula kabupaten
Menunggu informasi selanjutnya
Mohon info jadwal ujian
Apakah sudah ada hasilnya
Saya mau tanya soal beasiswa
Ini untuk tingkat SMA atau SMP
Kuotanya berapa orang
Rapatnya diadakan hari Senin
Pesertanya dari beberapa kecamatan
Link pendaftarannya mana
Bisa dibagikan jadwal lengkapnya
Kegiatan dimulai pukul delapan pagi
Saya kemarin ikut acara ini
Berapa lama programnya
Apakah ada seleksi tahap kedua
Pengumuman hasil kapan
Narasumbernya dari dinas pendidikan
Ditunggu kabar berikutnya
Sekolah saya juga ikut
Ini programnya dari kementerian
Apakah wajib membawa laptop
Tes dilaksanakan minggu depan`,
	}
	var out []Example
	for _, label := range []string{"positive", "neutral", "negative"} { // urutan tetap → hasil evaluasi konsisten
		for _, line := range strings.Split(set[label], "\n") {
			if line = strings.TrimSpace(line); line != "" {
				out = append(out, Example{Features: SentimentFeatures(line), Label: label, Text: line})
			}
		}
	}
	return out
}()
