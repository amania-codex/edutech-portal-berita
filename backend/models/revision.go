package models

import "time"

// ArticleRevision — salinan isi berita setiap kali disimpan, untuk melihat perbedaan
// antar versi dan mengembalikan versi lama.
type ArticleRevision struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	ArticleID uint      `json:"articleId" gorm:"not null;index"`
	CreatedAt time.Time `json:"createdAt"`
	UserID    uint      `json:"userId"`
	UserName  string    `json:"userName" gorm:"type:varchar(100)"`
	Note      string    `json:"note" gorm:"type:varchar(255)"`
	Title     string    `json:"title" gorm:"type:varchar(255)"`
	Excerpt   string    `json:"excerpt" gorm:"type:text"`
	Content   string    `json:"content,omitempty" gorm:"type:longtext"`
	ImageURL  string    `json:"imageUrl" gorm:"type:varchar(500)"`
	Category  string    `json:"category" gorm:"type:varchar(100)"`
	Tags      string    `json:"tags" gorm:"type:varchar(500)"`
	Author    string    `json:"author" gorm:"type:varchar(100)"`
}
