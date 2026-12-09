package handlers

import (
	"encoding/json"
	"math/rand"
	"sync"
	"time"

	"news-portal-backend/database"
	"news-portal-backend/models"
	"news-portal-backend/nlp"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// ---------- Uji A/B judul (Thompson Sampling, hadiah = baca berkualitas) ----------
//
// Redaksi boleh memberi satu judul alternatif. Di kartu berita, browser pembaca memilih
// varian dengan Thompson Sampling: ambil sampel Beta tiap varian dari data "baca berkualitas
// per tayang", pakai yang terbesar (lengket selama satu sesi). Hadiahnya bukan sekadar klik,
// melainkan klik yang diikuti baca dengan kualitas ≥ 0,5 — judul umpan klik yang langsung
// ditinggal pembaca tidak akan menang. Varian yang unggul makin sering tampil.

const (
	headlineGoodQuality = 0.5
	headlineMaxActive   = 50
	headlineCacheTTL    = 30 * time.Second
	headlineMinImp      = 100  // tayangan minimal per varian sebelum pemenang diumumkan
	headlineWinChance   = 0.95 // peluang unggul minimal untuk diumumkan sebagai pemenang
)

type headlineVariant struct {
	Impressions int64 `json:"impressions"`
	Clicks      int64 `json:"clicks"`
	GoodReads   int64 `json:"goodReads"`
}

type headlineExp struct {
	ID       uint               `json:"id"`
	Slug     string             `json:"slug"`
	Title    string             `json:"title"`
	Alt      string             `json:"alt"`
	Variants [2]headlineVariant `json:"variants"`
	Chance   float64            `json:"chanceAlt"`
	Winner   int                `json:"winner"` // -1 = belum ada
}

var (
	headlineMu    sync.Mutex
	headlineCache []headlineExp
	headlineAt    time.Time
)

func invalidateHeadlines() {
	headlineMu.Lock()
	headlineAt = time.Time{}
	headlineMu.Unlock()
}

// betaOf — distribusi Beta(1 + baca berkualitas, 1 + tayang − baca berkualitas) satu varian.
func (v headlineVariant) betaOf() (float64, float64) {
	good := min(max(v.GoodReads, 0), max(v.Impressions, 0))
	return 1 + float64(good), 1 + float64(max(v.Impressions, 0)-good)
}

// evaluateHeadline mengisi peluang judul alternatif lebih baik (Monte Carlo dari dua sampel Beta)
// dan pemenang bila sudah jelas.
func evaluateHeadline(e *headlineExp, rng *rand.Rand) {
	const rounds = 4000
	a0, b0 := e.Variants[0].betaOf()
	a1, b1 := e.Variants[1].betaOf()
	wins := 0
	for r := 0; r < rounds; r++ {
		if nlp.SampleBeta(rng, a1, b1) > nlp.SampleBeta(rng, a0, b0) {
			wins++
		}
	}
	e.Chance = float64(wins) / rounds
	e.Winner = -1
	if e.Variants[0].Impressions >= headlineMinImp && e.Variants[1].Impressions >= headlineMinImp {
		if e.Chance >= headlineWinChance {
			e.Winner = 1
		} else if e.Chance <= 1-headlineWinChance {
			e.Winner = 0
		}
	}
}

// loadHeadline — data uji satu berita (nil bila tidak sedang diuji).
func loadHeadline(a *models.Article) *headlineExp {
	if a.AltTitle == "" {
		return nil
	}
	e := &headlineExp{ID: a.ID, Slug: a.Slug, Title: a.Title, Alt: a.AltTitle}
	var stats []models.HeadlineStat
	database.DB.Where("article_id = ?", a.ID).Find(&stats)
	for _, s := range stats {
		if s.Variant == 0 || s.Variant == 1 {
			e.Variants[s.Variant] = headlineVariant{s.Impressions, s.Clicks, s.GoodReads}
		}
	}
	evaluateHeadline(e, rand.New(rand.NewSource(int64(a.ID))))
	return e
}

// activeHeadlines — semua uji judul yang sedang berjalan (berita terbit dengan judul alternatif).
func activeHeadlines() []headlineExp {
	headlineMu.Lock()
	defer headlineMu.Unlock()
	if time.Since(headlineAt) < headlineCacheTTL {
		return headlineCache
	}
	var rows []models.Article
	database.DB.Select("id", "slug", "title", "alt_title").
		Where("is_published = ? AND alt_title <> ''", true).Order("created_at desc").Limit(headlineMaxActive).Find(&rows)
	out := make([]headlineExp, 0, len(rows))
	for i := range rows {
		if e := loadHeadline(&rows[i]); e != nil {
			out = append(out, *e)
		}
	}
	headlineCache, headlineAt = out, time.Now()
	return out
}

func isActiveHeadline(id uint) bool {
	for _, e := range activeHeadlines() {
		if e.ID == id {
			return true
		}
	}
	return false
}

// GetActiveHeadlines — GET /api/headlines/active (publik, dipakai browser untuk memilih varian).
func GetActiveHeadlines(c *fiber.Ctx) error {
	return c.JSON(activeHeadlines())
}

// TrackHeadline — POST /api/headlines/track (teks JSON lewat sendBeacon):
// {"imp":[{"id":1,"v":0}], "click":{"id":1,"v":1}}
func TrackHeadline(c *fiber.Ctx) error {
	type hv struct {
		ID uint `json:"id"`
		V  int  `json:"v"`
	}
	var in struct {
		Imp   []hv `json:"imp"`
		Click *hv  `json:"click"`
	}
	if err := json.Unmarshal(c.Body(), &in); err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false})
	}
	if len(in.Imp) > 30 {
		in.Imp = in.Imp[:30]
	}
	seen := map[uint]bool{}
	for _, x := range in.Imp {
		if (x.V == 0 || x.V == 1) && !seen[x.ID] && isActiveHeadline(x.ID) {
			seen[x.ID] = true
			bumpHeadline(x.ID, x.V, "impressions")
		}
	}
	if x := in.Click; x != nil && (x.V == 0 || x.V == 1) && isActiveHeadline(x.ID) {
		bumpHeadline(x.ID, x.V, "clicks")
	}
	return c.JSON(fiber.Map{"success": true})
}

func bumpHeadline(id uint, v int, col string) {
	database.DB.Exec("INSERT INTO headline_stats (article_id, variant, "+col+") VALUES (?, ?, 1) ON DUPLICATE KEY UPDATE "+col+" = "+col+" + 1", id, v)
}

// recordHeadlineRead — dari laporan kualitas baca: pembaca datang lewat varian v.
func recordHeadlineRead(id uint, v int, quality float64) {
	if (v == 0 || v == 1) && quality >= headlineGoodQuality && isActiveHeadline(id) {
		bumpHeadline(id, v, "good_reads")
	}
}

// resetHeadline — judul atau judul alternatif diganti: hasil lama tidak berlaku lagi.
func resetHeadline(db *gorm.DB, id uint) {
	db.Where("article_id = ?", id).Delete(&models.HeadlineStat{})
	invalidateHeadlines()
}

// GetHeadlineResult — GET /api/news/:id/headline (staf): hasil uji judul untuk editor.
func GetHeadlineResult(c *fiber.Ctx) error {
	var a models.Article
	if err := database.DB.Select("id", "slug", "title", "alt_title", "author_id", "status").First(&a, c.Params("id")).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "Berita tidak ditemukan."})
	}
	e := loadHeadline(&a)
	if e == nil {
		return c.JSON(fiber.Map{"active": false})
	}
	return c.JSON(fiber.Map{"active": true, "experiment": e, "minImpressions": headlineMinImp, "winChance": headlineWinChance})
}

// headlinesStatus — ringkasan untuk halaman Algoritma.
func headlinesStatus() fiber.Map {
	list := activeHeadlines()
	return fiber.Map{"active": len(list), "items": list, "minImpressions": headlineMinImp, "winChance": headlineWinChance, "goodQuality": headlineGoodQuality}
}
