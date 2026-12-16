package models

import "time"

// NewsletterSubscriber — pendaftar newsletter dari beranda.
// Newsletter baru dikirim setelah pemilik email menekan tautan konfirmasi (ConfirmedAt terisi),
// supaya orang lain tidak bisa mendaftarkan alamat yang bukan miliknya.
type NewsletterSubscriber struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	Email     string    `json:"email" gorm:"type:varchar(150);uniqueIndex;not null"`
	CreatedAt time.Time `json:"created_at"`

	// Kunci rahasia di tautan konfirmasi & berhenti berlangganan
	Token string `json:"-" gorm:"type:varchar(64);not null;default:'';index"`
	// Email konfirmasi: NULL = belum/perlu dikirim
	ConfirmSentAt *time.Time `json:"-"`
	ConfirmCount  int        `json:"-" gorm:"not null;default:0"`
	ConfirmedAt   *time.Time `json:"confirmed_at" gorm:"index"`
	// Edisi terakhir yang diterima (tanggal WIB, mis. 2026-12-16), agar tidak terkirim dua kali
	LastEdition string     `json:"last_edition" gorm:"type:varchar(10);not null;default:''"`
	LastSentAt  *time.Time `json:"last_sent_at"`
	// Kegagalan beruntun; berhenti dicoba setelah beberapa kali
	FailCount int        `json:"fail_count" gorm:"not null;default:0"`
	RetryAt   *time.Time `json:"-"`
}
