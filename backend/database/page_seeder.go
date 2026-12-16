package database

import (
	"errors"
	"log"

	"news-portal-backend/models"

	"gorm.io/gorm"
)

// Halaman bawaan dibuat SEKALI (ditandai di tabel settings). Bila admin mengubah atau menghapusnya
// dari Dashboard > Halaman, halaman itu tidak dibuat ulang saat server dijalankan lagi.
const privacySeedKey = "seed_privacy_page"

func seedPrivacyPage() {
	// Halaman yang sudah ada: hanya kalimat newsletter lama yang diganti, suntingan admin tetap utuh
	DB.Exec("UPDATE pages SET content = REPLACE(content, ?, ?) WHERE slug = 'kebijakan-privasi'", oldNewsletterText, newNewsletterText)
	var flag models.Setting
	if err := DB.Where("`key` = ?", privacySeedKey).First(&flag).Error; err == nil {
		return
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return
	}
	var existing models.Page
	if err := DB.Unscoped().Where("slug = ?", "kebijakan-privasi").First(&existing).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		page := models.Page{Title: "Kebijakan Privasi", Slug: "kebijakan-privasi", Content: privacyContent, MenuOrder: 90, IsPublished: true}
		if err := DB.Create(&page).Error; err != nil {
			log.Println("Gagal membuat halaman Kebijakan Privasi:", err)
			return
		}
		log.Println("Halaman Kebijakan Privasi dibuat.")
	}
	DB.Save(&models.Setting{Key: privacySeedKey, Value: "1"})
}

const oldNewsletterText = "Bila berlangganan newsletter, kami hanya menyimpan alamat email Anda dan waktu berlangganan, khusus untuk mengirimkan newsletter."
const newNewsletterText = "Bila berlangganan newsletter, kami menyimpan alamat email Anda, waktu berlangganan, dan tanggal kiriman terakhir, khusus untuk mengirimkan newsletter. Newsletter baru dikirim setelah Anda menekan tautan konfirmasi di email, dan pengirimannya memakai penyedia layanan email. Setiap email memuat tautan berhenti berlangganan; begitu ditekan, alamat Anda dihapus. Alamat yang tidak pernah dikonfirmasi dihapus setelah 30 hari."

const privacyContent = `Halaman ini menjelaskan data apa saja yang dikumpulkan EduTech News Portal, untuk apa data itu dipakai, dan pilihan yang Anda miliki. Kami berusaha mengumpulkan sesedikit mungkin data dan tidak menjual data pembaca kepada siapa pun.

## Membaca berita tanpa akun
Anda dapat membaca seluruh berita tanpa mendaftar. Untuk mengukur berita mana yang dibaca, sistem menghitung tayangan, lama membaca, dan seberapa jauh halaman digulir. Data ini disimpan sebagai angka gabungan per berita (misalnya "120 tayangan hari ini"), bukan sebagai riwayat pribadi yang terhubung dengan identitas Anda.
Hal yang sama berlaku untuk klik pada blok rekomendasi (Berita Terkait, Pilihan untuk Anda, Trending, Ikuti Perkembangan, Baca Selanjutnya), tayangan dan klik poster iklan, serta uji judul berita. Semuanya dicatat sebagai jumlah, tanpa nama atau alamat email.

## Data yang tersimpan di perangkat Anda
Beberapa data disimpan di browser Anda sendiri (localStorage dan sessionStorage), bukan di server kami:
- Riwayat baca singkat (paling banyak 50 berita terakhir) untuk menyusun "Pilihan untuk Anda". Daftar ini hanya dikirim ke server saat rekomendasi diminta dan tidak disimpan di sana. Anda dapat menghapusnya kapan saja lewat tombol di beranda.
- Pilihan tema terang atau gelap.
- Data sementara selama tab browser terbuka, misalnya berita yang terakhir dibaca dan versi judul yang sedang ditampilkan. Data ini hilang sendiri saat tab ditutup.
Anda dapat menghapus semua data ini melalui pengaturan browser.

## Akun pembaca
Saat mendaftar atau masuk dengan Google, kami menyimpan nama, alamat email, dan kata sandi yang sudah diacak (tidak dapat dibaca kembali). Untuk masuk dengan Google, kami juga menyimpan nomor pengenal akun Google Anda; kami tidak menerima kata sandi Google Anda. Nomor telepon, foto profil, dan bio hanya tersimpan bila Anda mengisinya sendiri.
Setelah masuk, browser menyimpan cookie sesi (auth_token) agar Anda tidak perlu masuk ulang. Cookie ini hanya dipakai untuk mengenali sesi Anda.
Pembaca yang masuk memiliki riwayat baca dan berita simpanan di akunnya, yang dapat Anda lihat di halaman profil. Riwayat baca beserta perkiraan seberapa tuntas setiap berita dibaca dipakai untuk menyusun rekomendasi berita.

## Komentar
Komentar ditampilkan bersama nama akun Anda. Sistem menilai nada komentar secara otomatis (positif, netral, atau negatif) dan menandai komentar yang perlu ditinjau untuk membantu moderasi. Redaksi dapat menghapus komentar yang melanggar aturan.

## Newsletter
` + newNewsletterText + `

## Pendaftaran event
Pendaftaran event menyimpan nama, email, nomor telepon, dan bukti pembayaran (untuk event berbayar). Data ini hanya dipakai panitia untuk mengelola peserta dan memverifikasi pembayaran.

## Alamat IP dan keamanan
Alamat IP dipakai sementara untuk membatasi jumlah permintaan agar situs terlindung dari spam dan serangan. Untuk akun redaksi, setiap perubahan di dasbor dicatat beserta alamat IP-nya sebagai bentuk pertanggungjawaban.

## Layanan pihak ketiga
- Google: untuk fitur "Masuk dengan Google" dan untuk memuat huruf (Google Fonts).
- YouTube: bagian video di beranda memakai mode privasi yang ditingkatkan (youtube-nocookie.com). Video yang disematkan di dalam berita dimuat langsung dari YouTube. Dalam kedua kasus, YouTube dapat menerapkan kebijakan dan cookie-nya sendiri.
Kami tidak memasang iklan pihak ketiga yang melacak pembaca dan tidak menjual atau menyewakan data pribadi.

## Hak Anda
Anda dapat mengubah data profil kapan saja dari halaman profil. Untuk meminta salinan atau penghapusan akun dan data Anda, hubungi redaksi melalui kontak yang tercantum di bagian bawah situs.

## Perubahan kebijakan
Kebijakan ini dapat diperbarui bila ada fitur baru. Perubahan penting akan diumumkan di situs ini.`
