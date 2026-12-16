package models

import (
	"time"

	"gorm.io/gorm"
)

type ReadingHistory struct {
	gorm.Model
	UserID uint      `json:"user_id" gorm:"not null;index"`
	NewsID uint      `json:"news_id" gorm:"not null;index"`
	ReadAt time.Time `json:"read_at" gorm:"not null"`
	// Kualitas baca terbaik pembaca untuk berita ini (0..1; 0 = belum diketahui), untuk "Pilihan untuk Anda"
	Engagement float64 `json:"-" gorm:"not null;default:0"`

	// Relasi virtual untuk API response
	NewsTitle    string `json:"news_title" gorm:"->;<-:false"`
	NewsSlug     string `json:"news_slug" gorm:"->;<-:false"`
	NewsImage    string `json:"news_image" gorm:"->;<-:false"`
	NewsCategory string `json:"news_category" gorm:"->;<-:false"`
}

type Bookmark struct {
	gorm.Model
	UserID uint `json:"user_id" gorm:"not null;index"`
	NewsID uint `json:"news_id" gorm:"not null;index"`

	// Relasi virtual untuk API response
	NewsTitle    string `json:"news_title" gorm:"->;<-:false"`
	NewsSlug     string `json:"news_slug" gorm:"->;<-:false"`
	NewsImage    string `json:"news_image" gorm:"->;<-:false"`
	NewsCategory string `json:"news_category" gorm:"->;<-:false"`
}
