package handlers

// Sinyal pembaca: kualitas baca (waktu baca aktif + kedalaman gulir) dan Trending "naik daun".
// Rumusnya ada di nlp/engagement.go & nlp/trend.go; berkas ini mengurus data & API-nya.

import (
	"encoding/json"
	"math"
	"sort"
	"sync"
	"time"

	"news-portal-backend/database"
	"news-portal-backend/models"
	"news-portal-backend/nlp"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

const (
	qualityPriorK = 10 // kekuatan rata-rata situs: setara 10 kunjungan
	trendWindow   = 6  // jendela "terbaru": 6 jam terakhir
	trendHistory  = 7 * 24
	trendHalfLife = 4.0 // bobot jam di jendela terbaru: exp(-umur/4)
	trendMinViews = 3   // di bawah ini belum dianggap ramai
	trendMinZ     = 1.0
)

// hourSlot — nomor jam sejak epoch Unix (tidak bergantung zona waktu database).
func hourSlot(t time.Time) int64 { return t.Unix() / 3600 }

// expectedReadSeconds — perkiraan waktu baca (read_time = menit pada 200 kata/menit).
func expectedReadSeconds(readTime int) float64 {
	return math.Max(30, float64(readTime)*60)
}

// TrackEngagement — POST /api/news/:id/engagement (publik, dibatasi per IP)
// Body (teks JSON, dikirim navigator.sendBeacon saat pembaca meninggalkan halaman):
// {"s": detik baca aktif, "d": kedalaman gulir 0..1}. Tidak menyimpan data pribadi; untuk pembaca
// yang login, kualitas bacanya juga dicatat di riwayat baca agar "Pilihan untuk Anda" lebih tepat.
func TrackEngagement(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return c.Status(404).JSON(fiber.Map{"success": false})
	}
	var in struct {
		S  float64 `json:"s"`
		D  float64 `json:"d"`
		HV *int    `json:"hv"` // varian judul yang diklik pembaca (uji A/B judul), bila ada
	}
	if err := json.Unmarshal(c.Body(), &in); err != nil || math.IsNaN(in.S) || math.IsNaN(in.D) {
		return c.Status(400).JSON(fiber.Map{"success": false})
	}
	var a models.Article
	if err := database.DB.Select("id", "read_time").Where("id = ? AND is_published = ?", id, true).First(&a).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"success": false})
	}
	exp := expectedReadSeconds(a.ReadTime)
	// tab yang ditinggal terbuka tidak boleh menggelembungkan rata-rata waktu baca
	sec := math.Max(0, math.Min(in.S, math.Max(3*exp, 600)))
	depth := math.Max(0, math.Min(1, in.D))
	q := nlp.ReadQuality(sec, depth, exp)
	full := 0
	if nlp.FullRead(sec, depth, exp) {
		full = 1
	}
	database.DB.Exec(`INSERT INTO article_daily_views (article_id, day, views, engaged, quality_sum, full_reads, read_seconds, depth_sum)
		VALUES (?, ?, 0, 1, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE engaged = engaged + 1, quality_sum = quality_sum + VALUES(quality_sum),
			full_reads = full_reads + VALUES(full_reads), read_seconds = read_seconds + VALUES(read_seconds), depth_sum = depth_sum + VALUES(depth_sum)`,
		a.ID, todayWIB(), q, full, sec, depth)
	if in.HV != nil {
		recordHeadlineRead(a.ID, *in.HV, q)
	}
	if claims := optionalClaims(c); claims != nil {
		database.DB.Model(&models.ReadingHistory{}).Where("user_id = ? AND news_id = ? AND engagement < ?", claims.UserID, a.ID, q).
			UpdateColumn("engagement", q)
	}
	return c.JSON(fiber.Map{"success": true, "quality": math.Round(q*100) / 100, "fullRead": full == 1})
}

// ---------- kualitas baca per berita ----------

type qualityStat struct {
	Engaged     int64
	QualitySum  float64
	FullReads   int64
	ReadSeconds float64
	DepthSum    float64
}

// articleQuality — kualitas baca per berita dalam `days` hari terakhir, beserta rata-rata situs (prior).
func articleQuality(days int) (map[uint]qualityStat, float64) {
	since := time.Now().In(wib).AddDate(0, 0, -days).Format("2006-01-02")
	var rows []struct {
		ArticleID   uint
		Engaged     int64
		QualitySum  float64
		FullReads   int64
		ReadSeconds float64
		DepthSum    float64
	}
	database.DB.Model(&models.ArticleDailyView{}).
		Select("article_id, SUM(engaged) AS engaged, SUM(quality_sum) AS quality_sum, SUM(full_reads) AS full_reads, SUM(read_seconds) AS read_seconds, SUM(depth_sum) AS depth_sum").
		Where("day >= ? AND engaged > 0", since).Group("article_id").Scan(&rows)
	out := make(map[uint]qualityStat, len(rows))
	var n int64
	var sum float64
	for _, r := range rows {
		out[r.ArticleID] = qualityStat{r.Engaged, r.QualitySum, r.FullReads, r.ReadSeconds, r.DepthSum}
		n += r.Engaged
		sum += r.QualitySum
	}
	prior := 0.0
	if n > 0 {
		prior = sum / float64(n)
	}
	return out, prior
}

// qualityBoosts — pengali peringkat 0,6..1,4 per berita (1 = sama dengan rata-rata situs / belum ada data).
func qualityBoosts(days int) map[uint]float64 {
	stats, prior := articleQuality(days)
	out := make(map[uint]float64, len(stats))
	for id, s := range stats {
		out[id] = nlp.QualityBoost(nlp.SmoothedQuality(s.QualitySum, s.Engaged, prior, qualityPriorK), prior)
	}
	return out
}

// ---------- Trending "naik daun" ----------

type trendItem struct {
	ID       uint    `json:"id"`
	Recent   int64   `json:"recent"`   // tayangan 6 jam terakhir (tanpa bobot)
	Expected float64 `json:"expected"` // tayangan berbobot yang diharapkan dari laju normalnya
	Z        float64 `json:"z"`        // skor lonjakan
	Boost    float64 `json:"boost"`    // pengali kualitas baca
	Score    float64 `json:"score"`
}

var trendCache struct {
	sync.Mutex
	at    time.Time
	items []trendItem
	site  float64
}

// risingTrend menghitung skor lonjakan semua berita yang dibaca 7 hari terakhir (disimpan 20 detik).
func risingTrend() ([]trendItem, float64) {
	trendCache.Lock()
	defer trendCache.Unlock()
	if time.Since(trendCache.at) < 20*time.Second {
		return trendCache.items, trendCache.site
	}
	now := hourSlot(time.Now())
	var rows []models.ArticleHourlyView
	database.DB.Where("slot > ?", now-trendHistory).Find(&rows)
	type acc struct {
		recentW, past float64
		recent        int64
	}
	per := map[uint]*acc{}
	for _, r := range rows {
		a := per[r.ArticleID]
		if a == nil {
			a = &acc{}
			per[r.ArticleID] = a
		}
		age := now - r.Slot
		if age < trendWindow {
			a.recentW += float64(r.Views) * math.Exp(-float64(age)/trendHalfLife)
			a.recent += r.Views
		} else {
			a.past += float64(r.Views)
		}
	}
	window := 0.0
	for h := 0; h < trendWindow; h++ {
		window += math.Exp(-float64(h) / trendHalfLife)
	}
	items := []trendItem{}
	site := 0.0
	if len(per) > 0 {
		ids := make([]uint, 0, len(per))
		for id := range per {
			ids = append(ids, id)
		}
		var arts []models.Article
		database.DB.Select("id", "created_at").Where("id IN ? AND is_published = ?", ids, true).Find(&arts)
		// lamanya masa lampau tiap berita: sejak terbit (paling lama 7 hari), di luar jendela terbaru
		pastHours := map[uint]float64{}
		rates := []float64{}
		for _, a := range arts {
			h := math.Min(float64(now-hourSlot(a.CreatedAt)), trendHistory) - trendWindow
			pastHours[a.ID] = math.Max(0, h)
			if h >= 24 && per[a.ID].past > 0 {
				rates = append(rates, per[a.ID].past/h)
			}
		}
		// laju situs = median laju berita yang sudah punya ≥1 hari data (tahan terhadap berita viral)
		site = nlp.Median(rates)
		if site == 0 {
			site = 0.1
		}
		quality, prior := articleQuality(7)
		for _, a := range arts {
			p := per[a.ID]
			z, e := nlp.TrendZ(nlp.TrendInput{Recent: p.recentW, Window: window, PastViews: p.past, PastHours: pastHours[a.ID]}, site)
			boost := 1.0
			if s, ok := quality[a.ID]; ok {
				boost = nlp.QualityBoost(nlp.SmoothedQuality(s.QualitySum, s.Engaged, prior, qualityPriorK), prior)
			}
			score := z
			if z > 0 {
				score = z * boost
			}
			items = append(items, trendItem{ID: a.ID, Recent: p.recent, Expected: math.Round(e*100) / 100, Z: math.Round(z*100) / 100, Boost: math.Round(boost*100) / 100, Score: score})
		}
		sort.Slice(items, func(i, j int) bool { return items[i].Score > items[j].Score })
	}
	trendCache.at, trendCache.items, trendCache.site = time.Now(), items, site
	return items, site
}

// PurgeOldHourlyViews menghapus tayangan per jam yang lebih tua dari 8 hari (dipanggil penjadwal).
func PurgeOldHourlyViews() {
	database.DB.Where("slot < ?", hourSlot(time.Now())-8*24).Delete(&models.ArticleHourlyView{})
}

// recordHourlyView — dipanggil setiap tayangan (recordView).
func recordHourlyView(db *gorm.DB, id uint) {
	db.Exec("INSERT INTO article_hourly_views (article_id, slot, views) VALUES (?, ?, 1) ON DUPLICATE KEY UPDATE views = views + 1", id, hourSlot(time.Now()))
}

// ---------- ringkasan untuk halaman Algoritma ----------

func readerSignalsStatus() fiber.Map {
	stats, prior := articleQuality(7)
	var n, full int64
	var sec, depth float64
	for _, s := range stats {
		n += s.Engaged
		full += s.FullReads
		sec += s.ReadSeconds
		depth += s.DepthSum
	}
	eng := fiber.Map{"visits": n, "articles": len(stats), "avgQuality": prior}
	if n > 0 {
		eng["avgSeconds"] = sec / float64(n)
		eng["avgDepth"] = depth / float64(n)
		eng["fullReadRate"] = float64(full) / float64(n)
	}
	// berita dengan kualitas baca terbaik (rata-rata Bayes, minimal 3 kunjungan terukur)
	type best struct {
		ID           uint    `json:"id"`
		Title        string  `json:"title"`
		Visits       int64   `json:"visits"`
		Quality      float64 `json:"quality"`
		FullReadRate float64 `json:"fullReadRate"`
		AvgSeconds   float64 `json:"avgSeconds"`
	}
	tops := []best{}
	for id, s := range stats {
		if s.Engaged >= 3 {
			tops = append(tops, best{ID: id, Visits: s.Engaged, Quality: nlp.SmoothedQuality(s.QualitySum, s.Engaged, prior, qualityPriorK),
				FullReadRate: float64(s.FullReads) / float64(s.Engaged), AvgSeconds: s.ReadSeconds / float64(s.Engaged)})
		}
	}
	sort.Slice(tops, func(i, j int) bool { return tops[i].Quality > tops[j].Quality })
	if len(tops) > 50 {
		tops = tops[:50]
	}
	items, site := risingTrend()
	if len(items) > 8 {
		items = items[:8]
	}
	ids := []uint{}
	for _, t := range tops {
		ids = append(ids, t.ID)
	}
	for _, t := range items {
		ids = append(ids, t.ID)
	}
	titles := map[uint]string{}
	if len(ids) > 0 {
		var arts []models.Article
		database.DB.Select("id", "title").Where("id IN ? AND is_published = ?", ids, true).Find(&arts)
		for _, a := range arts {
			titles[a.ID] = a.Title
		}
	}
	// hanya berita yang masih terbit (yang sudah dihapus/ditarik tidak ditampilkan)
	shown := []best{}
	for _, t := range tops {
		if title, ok := titles[t.ID]; ok && len(shown) < 5 {
			t.Title = title
			shown = append(shown, t)
		}
	}
	tops = shown
	trend := make([]fiber.Map, 0, len(items))
	for _, t := range items {
		trend = append(trend, fiber.Map{"id": t.ID, "title": titles[t.ID], "recent": t.Recent, "expected": t.Expected, "z": t.Z, "boost": t.Boost})
	}
	eng["top"] = tops
	return fiber.Map{"engagement": eng, "trending": fiber.Map{"siteRate": site, "windowHours": trendWindow, "items": trend}, "reco": recoStatus(), "bestTime": bestTimeFor(""), "stories": storiesStatus(), "headlines": headlinesStatus()}
}

// ---------- efektivitas blok rekomendasi (CTR) ----------

// recoBlocks — blok rekomendasi yang diukur dan namanya di dashboard.
var recoBlocks = []struct{ Key, Label string }{
	{"related", "Berita Terkait"},
	{"foryou", "Pilihan untuk Anda"},
	{"trending", "Trending"},
	{"story", "Ikuti Perkembangan"},
	{"next", "Baca Selanjutnya"},
}

func isRecoBlock(b string) bool {
	for _, x := range recoBlocks {
		if x.Key == b {
			return true
		}
	}
	return false
}

// TrackReco — POST /api/reco/track (publik, dibatasi per IP)
// Body (teks JSON): {"imp": ["related", ...]} saat blok terlihat (sekali per halaman), atau
// {"click": "related"} saat salah satu beritanya diklik.
func TrackReco(c *fiber.Ctx) error {
	var in struct {
		Imp   []string `json:"imp"`
		Click string   `json:"click"`
	}
	if err := json.Unmarshal(c.Body(), &in); err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false})
	}
	day := todayWIB()
	seen := map[string]bool{}
	n := 0
	for _, b := range in.Imp {
		if isRecoBlock(b) && !seen[b] {
			seen[b] = true
			n++
			database.DB.Exec("INSERT INTO reco_stats (block, day, impressions, clicks) VALUES (?, ?, 1, 0) ON DUPLICATE KEY UPDATE impressions = impressions + 1", b, day)
		}
	}
	if isRecoBlock(in.Click) {
		n++
		database.DB.Exec("INSERT INTO reco_stats (block, day, impressions, clicks) VALUES (?, ?, 0, 1) ON DUPLICATE KEY UPDATE clicks = clicks + 1", in.Click, day)
	}
	if n == 0 {
		return c.Status(400).JSON(fiber.Map{"success": false})
	}
	return c.JSON(fiber.Map{"success": true})
}

// recoStatus — CTR tiap blok rekomendasi 7 & 30 hari terakhir, plus tren harian 14 hari.
func recoStatus() []fiber.Map {
	now := time.Now().In(wib)
	since30 := now.AddDate(0, 0, -29).Format("2006-01-02")
	since7 := now.AddDate(0, 0, -6).Format("2006-01-02")
	since14 := now.AddDate(0, 0, -13).Format("2006-01-02")
	var rows []models.RecoStat
	database.DB.Where("day >= ?", since30).Order("day").Find(&rows)
	type agg struct{ imp, clk int64 }
	ctr := func(a agg) float64 {
		if a.imp == 0 {
			return 0
		}
		return float64(a.clk) / float64(a.imp)
	}
	out := []fiber.Map{}
	for _, b := range recoBlocks {
		var w7, w30 agg
		daily := []fiber.Map{}
		for _, r := range rows {
			if r.Block != b.Key {
				continue
			}
			w30.imp += r.Impressions
			w30.clk += r.Clicks
			if r.Day >= since7 {
				w7.imp += r.Impressions
				w7.clk += r.Clicks
			}
			if r.Day >= since14 {
				daily = append(daily, fiber.Map{"day": r.Day, "impressions": r.Impressions, "clicks": r.Clicks})
			}
		}
		out = append(out, fiber.Map{"block": b.Key, "label": b.Label,
			"impressions7": w7.imp, "clicks7": w7.clk, "ctr7": ctr(w7),
			"impressions30": w30.imp, "clicks30": w30.clk, "ctr30": ctr(w30), "daily": daily})
	}
	return out
}
