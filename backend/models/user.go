package models

import (
	"time"

	"gorm.io/gorm"
)

// User model — MVC Model layer
type User struct {
	gorm.Model
	Name          string     `json:"name" gorm:"type:varchar(100);not null"`
	Email         string     `json:"email" gorm:"type:varchar(150);unique;not null"`
	Password      string     `json:"-" gorm:"type:varchar(255);not null"`
	Role          string     `json:"role" gorm:"type:varchar(20);default:'user'"`
	Phone         string     `json:"phone" gorm:"type:varchar(50)"`
	Avatar        string     `json:"avatar" gorm:"type:varchar(500)"`
	Bio           string     `json:"bio" gorm:"type:text"`
	ResetCode     string     `json:"-" gorm:"type:varchar(64)"`
	ResetCodeExp  *time.Time `json:"-"`
	ResetAttempts int        `json:"-" gorm:"default:0"`
	// Akun yang dinonaktifkan admin tidak bisa masuk; tulisannya tetap ada.
	Suspended   bool       `json:"suspended" gorm:"not null;default:false"`
	LastLoginAt *time.Time `json:"lastLoginAt"`
	// ID akun Google (masuk dengan Google); kosong bila belum pernah
	GoogleID string `json:"-" gorm:"type:varchar(64);index"`
	// Akun dibuat lewat Google dan pemiliknya belum pernah membuat password (isi Password acak)
	PasswordUnset bool `json:"-" gorm:"not null;default:false"`
}

// Peran akun. Staf redaksi (admin, editor, penulis, kontributor) bisa masuk dashboard.
const (
	RoleAdmin   = "admin"
	RoleEditor  = "editor"
	RolePenulis = "penulis"
	// Kontributor menulis, tetapi tulisannya baru terbit setelah disetujui editor/admin
	RoleKontributor = "kontributor"
	RoleUser        = "user"
)

// IsStaffRole — peran yang boleh menulis berita.
func IsStaffRole(role string) bool {
	return role == RoleAdmin || role == RoleEditor || role == RolePenulis || role == RoleKontributor
}
