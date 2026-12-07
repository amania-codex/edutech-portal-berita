package models

// ArticleCovisit — berapa kali dua berita dibaca berurutan dalam satu kunjungan
// ("pembaca juga membaca"). Pasangan disimpan sekali: AID < BID.
type ArticleCovisit struct {
	AID   uint  `gorm:"column:a_id;primaryKey;autoIncrement:false"`
	BID   uint  `gorm:"column:b_id;primaryKey;autoIncrement:false;index"`
	Count int64 `gorm:"not null;default:0"`
}

// ArticleDailyView — tayangan berita per hari (tanggal WIB), untuk Trending.
type ArticleDailyView struct {
	ArticleID uint   `gorm:"primaryKey;autoIncrement:false"`
	Day       string `gorm:"type:varchar(10);primaryKey;index"`
	Views     int64  `gorm:"not null;default:0"`
}
