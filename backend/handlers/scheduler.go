package handlers

import (
	"log"
	"time"

	"news-portal-backend/database"
	"news-portal-backend/models"
)

// PublishScheduled menerbitkan berita terjadwal yang waktunya sudah tiba. Tanggal berita
// disamakan dengan waktu terbit agar tampil sebagai berita terbaru.
func PublishScheduled() int {
	now := time.Now()
	var due []models.Article
	database.DB.Select("id", "title", "publish_at").Where("status = ? AND publish_at IS NOT NULL AND publish_at <= ?", "scheduled", now).Find(&due)
	for _, a := range due {
		res := database.DB.Model(&models.Article{}).Where("id = ? AND status = ?", a.ID, "scheduled").
			Updates(map[string]interface{}{"status": "published", "is_published": true, "created_at": *a.PublishAt})
		if res.RowsAffected == 0 {
			continue
		}
		database.DB.Create(&models.ActivityLog{
			UserName: "Sistem (jadwal)", Action: "terbitkan", TargetType: "berita", TargetID: a.ID,
			TargetTitle: truncate(a.Title, 255), Detail: "Terbit otomatis sesuai jadwal " + a.PublishAt.In(wib).Format("02/01/2006 15:04") + " WIB",
		})
	}
	if len(due) > 0 {
		MarkRecommendDirty()
	}
	return len(due)
}

// RunScheduler memeriksa berita terjadwal setiap 30 detik (dijalankan sebagai goroutine dari main).
func RunScheduler() {
	defer func() {
		if r := recover(); r != nil {
			log.Println("Penjadwal berita berhenti:", r)
		}
	}()
	BackfillReaderHours()
	var purged time.Time
	for {
		if n := PublishScheduled(); n > 0 {
			log.Printf("Penjadwal: %d berita terbit otomatis", n)
		}
		// tayangan per jam (Trending naik daun) cukup 8 hari terakhir
		if time.Since(purged) > time.Hour {
			PurgeOldHourlyViews()
			PurgeOldReaderHours()
			purged = time.Now()
		}
		time.Sleep(30 * time.Second)
	}
}
