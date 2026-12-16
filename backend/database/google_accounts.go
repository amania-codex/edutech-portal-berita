package database

import "log"

// markGoogleOnlyAccounts menandai akun lama yang dibuat lewat Google dan belum pernah membuat
// password, dikenali dari pemberitahuan sistemnya. Dijalankan sekali saat kolomnya baru ditambahkan.
// Tanpa tanda ini, halaman Ganti Password meminta password lama yang tidak pernah mereka miliki.
func markGoogleOnlyAccounts() {
	res := DB.Exec(`UPDATE users u SET u.password_unset = 1
		WHERE u.google_id <> ''
		  AND EXISTS (SELECT 1 FROM notifications n WHERE n.user_id = u.id AND n.type = 'system' AND n.message LIKE '%Akun Anda dibuat lewat Google.')
		  AND NOT EXISTS (SELECT 1 FROM notifications n WHERE n.user_id = u.id AND n.type = 'system' AND n.message LIKE 'Keamanan Akun: Kata sandi%')`)
	if res.Error != nil {
		log.Println("Gagal menandai akun Google tanpa password:", res.Error)
	} else if res.RowsAffected > 0 {
		log.Printf("%d akun Google tanpa password ditandai.", res.RowsAffected)
	}
}
