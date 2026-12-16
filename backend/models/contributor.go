package models

import "time"

// Status pendaftaran kontributor
const (
	ContributorBaru      = "baru"
	ContributorDisetujui = "disetujui"
	ContributorDitolak   = "ditolak"
)

// ContributorApplication — pendaftaran pembaca yang ingin menulis berita kampusnya.
// Satu akun satu baris: mendaftar lagi setelah ditolak memperbarui baris yang sama.
type ContributorApplication struct {
	ID         uint       `json:"id" gorm:"primaryKey"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"-"`
	AppliedAt  time.Time  `json:"appliedAt" gorm:"index"`
	UserID     uint       `json:"userId" gorm:"not null;uniqueIndex"`
	Phone      string     `json:"phone" gorm:"type:varchar(20);not null"` // selalu berawalan kode negara, tanpa "+"
	Campus     string     `json:"campus" gorm:"type:varchar(150);not null"`
	Unit       string     `json:"unit" gorm:"type:varchar(150)"`         // jurusan / unit kerja
	Kind       string     `json:"kind" gorm:"type:varchar(20);not null"` // humas, dosen, mahasiswa, media
	Reason     string     `json:"reason" gorm:"type:text"`
	SampleURL  string     `json:"sampleUrl" gorm:"type:varchar(500)"`
	Status     string     `json:"status" gorm:"type:varchar(20);not null;index"`
	Note       string     `json:"note" gorm:"type:varchar(500)"` // alasan penolakan, dibaca pendaftar
	ReviewedBy uint       `json:"-"`
	ReviewedAt *time.Time `json:"reviewedAt"`
}
