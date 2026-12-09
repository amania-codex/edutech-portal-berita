package handlers

import (
	"sync"
	"time"

	"news-portal-backend/database"
	"news-portal-backend/models"
	"news-portal-backend/nlp"

	"github.com/gofiber/fiber/v2"
)

// ---------- Jam terbit terbaik (saran untuk redaksi) ----------
// Pola jam baca per kategori (reader_hour_stats, 28 hari) + banyaknya berita baru per jam
// → nlp.PublishReach. Lihat nlp/besttime.go untuk rumusnya.

const (
	bestTimeDays     = 28
	bestTimeKeepDays = 35
	bestTimeCacheTTL = time.Minute
	bestTimeMinViews = 100 // di bawah ini saran ditandai "data belum cukup"
)

type bestTimeEntry struct {
	at   time.Time
	data fiber.Map
}

var (
	bestTimeMu    sync.Mutex
	bestTimeCache = map[string]bestTimeEntry{}
)

// recordReaderHour — dipanggil setiap tayangan (recordView): +1 untuk kategori berita pada jam WIB ini.
func recordReaderHour(id uint) {
	now := time.Now().In(wib)
	database.DB.Exec(`INSERT INTO reader_hour_stats (category, day, hour, views)
		SELECT COALESCE(category_slug, ''), ?, ?, 1 FROM articles WHERE id = ?
		ON DUPLICATE KEY UPDATE views = views + 1`, now.Format("2006-01-02"), now.Hour(), id)
}

// PurgeOldReaderHours membuang statistik jam baca yang lebih tua dari 35 hari.
func PurgeOldReaderHours() {
	database.DB.Where("day < ?", time.Now().In(wib).AddDate(0, 0, -bestTimeKeepDays).Format("2006-01-02")).Delete(&models.ReaderHourStat{})
}

// BackfillReaderHours mengisi statistik jam baca dari tayangan per jam (8 hari terakhir)
// bila tabelnya masih kosong — agar saran langsung tersedia setelah fitur ini dipasang.
func BackfillReaderHours() {
	var n int64
	if database.DB.Model(&models.ReaderHourStat{}).Count(&n); n > 0 {
		return
	}
	var rows []struct {
		Slot  int64
		Cat   string
		Views int64
	}
	database.DB.Raw(`SELECT h.slot, COALESCE(a.category_slug, '') AS cat, SUM(h.views) AS views
		FROM article_hourly_views h JOIN articles a ON a.id = h.article_id
		GROUP BY h.slot, cat`).Scan(&rows)
	agg := map[models.ReaderHourStat]int64{}
	for _, r := range rows {
		t := time.Unix(r.Slot*3600, 0).In(wib)
		agg[models.ReaderHourStat{Category: r.Cat, Day: t.Format("2006-01-02"), Hour: t.Hour()}] += r.Views
	}
	out := make([]models.ReaderHourStat, 0, len(agg))
	for k, v := range agg {
		k.Views = v
		out = append(out, k)
	}
	if len(out) > 0 {
		database.DB.CreateInBatches(out, 500)
	}
}

// nextOccurrence — jam h:00 WIB berikutnya yang masih minimal 15 menit dari sekarang.
func nextOccurrence(now time.Time, hour int) time.Time {
	now = now.In(wib)
	t := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, wib)
	if t.Before(now.Add(15 * time.Minute)) {
		t = t.AddDate(0, 0, 1)
	}
	return t
}

// bestTimeFor menghitung saran jam terbit untuk satu kategori (slug; "" = seluruh situs).
func bestTimeFor(cat string) fiber.Map {
	bestTimeMu.Lock()
	if e, ok := bestTimeCache[cat]; ok && time.Since(e.at) < bestTimeCacheTTL {
		bestTimeMu.Unlock()
		return e.data
	}
	bestTimeMu.Unlock()

	now := time.Now().In(wib)
	since := now.AddDate(0, 0, -bestTimeDays)
	var rows []struct {
		Category string
		Hour     int
		N        int64
	}
	database.DB.Model(&models.ReaderHourStat{}).Select("category, hour, SUM(views) AS n").
		Where("day >= ?", since.Format("2006-01-02")).Group("category, hour").Scan(&rows)
	var all, catViews, pubs [24]float64
	var nAll, nCat int64
	for _, r := range rows {
		if r.Hour < 0 || r.Hour > 23 {
			continue
		}
		all[r.Hour] += float64(r.N)
		nAll += r.N
		if cat != "" && r.Category == cat {
			catViews[r.Hour] += float64(r.N)
			nCat += r.N
		}
	}
	if cat == "" {
		catViews, nCat = all, nAll
	}
	var created []time.Time
	database.DB.Model(&models.Article{}).Where("is_published = ? AND created_at >= ?", true, since).Pluck("created_at", &created)
	for _, t := range created {
		pubs[t.In(wib).Hour()] += 1.0 / bestTimeDays
	}

	scores := nlp.PublishReach(catViews, all, pubs, nlp.BestTimePrior)
	var mean float64
	for _, s := range scores {
		mean += s.Score / 24
	}
	best := []fiber.Map{}
	for _, s := range nlp.TopHours(scores, 3, 2) {
		lift := 0.0
		if mean > 0 {
			lift = s.Score / mean
		}
		best = append(best, fiber.Map{
			"hour": s.Hour, "score": s.Score, "lift": lift,
			"nextAt": nextOccurrence(now, s.Hour).Format("2006-01-02T15:04"),
		})
	}
	data := fiber.Map{
		"category": cat, "categoryViews": nCat, "totalViews": nAll, "days": bestTimeDays,
		"published": len(created), "enough": nAll >= bestTimeMinViews,
		"hours": scores, "best": best,
	}
	bestTimeMu.Lock()
	if len(bestTimeCache) > 200 {
		bestTimeCache = map[string]bestTimeEntry{}
	}
	bestTimeCache[cat] = bestTimeEntry{time.Now(), data}
	bestTimeMu.Unlock()
	return data
}

// GetBestTime — GET /api/news/best-time?category= (staf): saran jam terbit untuk kategori berita.
func GetBestTime(c *fiber.Ctx) error {
	cat := ""
	if name := c.Query("category"); name != "" {
		cat = categorySlugFor(name)
	}
	return c.JSON(bestTimeFor(cat))
}
