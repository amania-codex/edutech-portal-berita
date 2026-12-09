package models

// ArticleCovisit — berapa kali dua berita dibaca berurutan dalam satu kunjungan
// ("pembaca juga membaca"). Pasangan disimpan sekali: AID < BID.
type ArticleCovisit struct {
	AID   uint  `gorm:"column:a_id;primaryKey;autoIncrement:false"`
	BID   uint  `gorm:"column:b_id;primaryKey;autoIncrement:false;index"`
	Count int64 `gorm:"not null;default:0"`
}

// ArticleDailyView — tayangan & kualitas baca berita per hari (tanggal WIB).
// Engaged..DepthSum diisi dari laporan browser saat pembaca meninggalkan halaman (lihat engagement.go).
type ArticleDailyView struct {
	ArticleID   uint    `gorm:"primaryKey;autoIncrement:false"`
	Day         string  `gorm:"type:varchar(10);primaryKey;index"`
	Views       int64   `gorm:"not null;default:0"`
	Engaged     int64   `gorm:"not null;default:0"` // kunjungan yang melaporkan waktu baca & gulir
	QualitySum  float64 `gorm:"not null;default:0"` // jumlah skor kualitas baca (0..1 per kunjungan)
	FullReads   int64   `gorm:"not null;default:0"` // kunjungan yang membaca sampai tuntas
	ReadSeconds float64 `gorm:"not null;default:0"` // jumlah detik baca aktif
	DepthSum    float64 `gorm:"not null;default:0"` // jumlah kedalaman gulir (0..1 per kunjungan)
}

// ArticleHourlyView — tayangan berita per jam (Slot = jam sejak epoch Unix), untuk Trending
// "naik daun". Hanya disimpan 8 hari terakhir.
type ArticleHourlyView struct {
	ArticleID uint  `gorm:"primaryKey;autoIncrement:false"`
	Slot      int64 `gorm:"primaryKey;autoIncrement:false;index"`
	Views     int64 `gorm:"not null;default:0"`
}

// RecoStat — tayang & klik blok rekomendasi per hari (tanggal WIB), untuk mengukur dampaknya.
// Block: related (Berita Terkait), foryou (Pilihan untuk Anda), trending (Trending).
type RecoStat struct {
	Block       string `gorm:"type:varchar(20);primaryKey"`
	Day         string `gorm:"type:varchar(10);primaryKey;index"`
	Impressions int64  `gorm:"not null;default:0"`
	Clicks      int64  `gorm:"not null;default:0"`
}
