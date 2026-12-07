package models

// BannerStat — jumlah tayang & klik poster per hari (tanggal WIB, format 2006-01-02).
type BannerStat struct {
	BannerID uint   `json:"bannerId" gorm:"primaryKey;autoIncrement:false"`
	Day      string `json:"day" gorm:"type:varchar(10);primaryKey"`
	Views    int64  `json:"views" gorm:"not null;default:0"`
	Clicks   int64  `json:"clicks" gorm:"not null;default:0"`
}
