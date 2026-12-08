package handlers

import (
	"regexp"
	"strings"
	"time"

	"news-portal-backend/database"
	"news-portal-backend/models"

	"github.com/gofiber/fiber/v2"
)

// Posisi poster di situs
// carousel = beberapa gambar potret bergantian di kolom samping; konten = di dalam isi berita
var bannerPlacements = map[string]bool{"header": true, "tengah": true, "kiri": true, "kanan": true, "carousel": true, "konten": true}

// GetActiveBanners — GET /api/banners (Publik): aktif dan sedang dalam jadwal tayang
func GetActiveBanners(c *fiber.Ctx) error {
	now := time.Now()
	banners := make([]models.Banner, 0)
	if err := database.DB.
		Where("is_active = ?", true).
		Where("(start_at IS NULL OR start_at <= ?) AND (end_at IS NULL OR end_at > ?)", now, now).
		Order("created_at desc, id desc").Find(&banners).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal mengambil data poster"})
	}
	// Urutan di tiap posisi: Thompson Sampling dari tayang & klik 30 hari terakhir (ai_engine.go)
	return c.JSON(orderBannersThompson(banners))
}

// GetAllBanners — GET /api/admin/banners (Admin)
func GetAllBanners(c *fiber.Ctx) error {
	banners := make([]models.Banner, 0)
	if err := database.DB.Order("created_at desc").Find(&banners).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal mengambil daftar poster"})
	}
	return c.JSON(banners)
}

type bannerInput struct {
	Title          string  `json:"title"`
	ImageUrl       string  `json:"image_url"`
	ImageMobileUrl *string `json:"image_mobile_url"`
	TargetUrl      string  `json:"target_url"`
	Placement      string  `json:"placement"`
	IsActive       *bool   `json:"is_active"`
	// Jadwal tayang (WIB, mis. 2026-12-08T06:00). Tidak dikirim = tidak diubah, "" = tanpa batas
	StartAt *string `json:"start_at"`
	EndAt   *string `json:"end_at"`

	start, end *time.Time
}

// parseOptionalTime: "" → nil; selain itu waktu WIB / RFC3339
func parseOptionalTime(s string) (*time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, true
	}
	t, err := parseEventTime(s)
	if err != nil {
		return nil, false
	}
	return &t, true
}

func (in *bannerInput) validate() string {
	in.Title = strings.TrimSpace(in.Title)
	in.ImageUrl = strings.TrimSpace(in.ImageUrl)
	in.TargetUrl = strings.TrimSpace(in.TargetUrl)
	if in.ImageMobileUrl != nil {
		v := strings.TrimSpace(*in.ImageMobileUrl)
		in.ImageMobileUrl = &v
	}
	if in.Placement == "" {
		in.Placement = "kanan"
	}
	var ok bool
	if in.StartAt != nil {
		if in.start, ok = parseOptionalTime(*in.StartAt); !ok {
			return "Tanggal mulai tayang tidak valid"
		}
	}
	if in.EndAt != nil {
		if in.end, ok = parseOptionalTime(*in.EndAt); !ok {
			return "Tanggal selesai tayang tidak valid"
		}
	}
	switch {
	case in.Title == "" || in.ImageUrl == "":
		return "Judul poster dan gambar wajib diisi"
	case !bannerPlacements[in.Placement]:
		return "Posisi poster tidak dikenal"
	case !safeURL(in.ImageUrl, false):
		return "Alamat gambar tidak valid"
	case in.ImageMobileUrl != nil && !safeURL(*in.ImageMobileUrl, true):
		return "Alamat gambar versi HP tidak valid"
	case !safeURL(in.TargetUrl, true):
		return "Tautan tujuan harus diawali http://, https://, atau /"
	case in.start != nil && in.end != nil && !in.end.After(*in.start):
		return "Tanggal selesai tayang harus setelah tanggal mulai"
	}
	return ""
}

// safeURL: kosong (bila boleh), path situs, atau http(s). Menolak javascript: dan sejenisnya.
func safeURL(u string, allowEmpty bool) bool {
	if u == "" {
		return allowEmpty
	}
	l := strings.ToLower(u)
	return strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://") || (strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//"))
}

// CreateBanner — POST /api/admin/banners (Admin)
func CreateBanner(c *fiber.Ctx) error {
	var input bannerInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": "Input tidak valid"})
	}
	if msg := input.validate(); msg != "" {
		return c.Status(400).JSON(fiber.Map{"message": msg})
	}
	banner := models.Banner{Title: input.Title, ImageUrl: input.ImageUrl, TargetUrl: input.TargetUrl, Placement: input.Placement,
		IsActive: input.IsActive == nil || *input.IsActive, StartAt: input.start, EndAt: input.end}
	if input.ImageMobileUrl != nil {
		banner.ImageMobileUrl = *input.ImageMobileUrl
	}
	if err := database.DB.Create(&banner).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal menyimpan poster"})
	}
	return c.Status(201).JSON(banner)
}

// UpdateBanner — PUT /api/admin/banners/:id (Admin)
func UpdateBanner(c *fiber.Ctx) error {
	var banner models.Banner
	if err := database.DB.First(&banner, c.Params("id")).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "Poster tidak ditemukan"})
	}
	var input bannerInput
	if err := c.BodyParser(&input); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": "Input tidak valid"})
	}
	if msg := input.validate(); msg != "" {
		return c.Status(400).JSON(fiber.Map{"message": msg})
	}
	// Jadwal lama yang tidak dikirim ikut diperiksa urutannya
	start, end := banner.StartAt, banner.EndAt
	if input.StartAt != nil {
		start = input.start
	}
	if input.EndAt != nil {
		end = input.end
	}
	if start != nil && end != nil && !end.After(*start) {
		return c.Status(400).JSON(fiber.Map{"message": "Tanggal selesai tayang harus setelah tanggal mulai"})
	}
	updates := map[string]interface{}{"title": input.Title, "image_url": input.ImageUrl, "target_url": input.TargetUrl, "placement": input.Placement}
	if input.IsActive != nil {
		updates["is_active"] = *input.IsActive
	}
	// Tidak dikirim = tidak diubah (mis. saat hanya mengganti posisi dari tabel)
	if input.ImageMobileUrl != nil {
		updates["image_mobile_url"] = *input.ImageMobileUrl
	}
	if input.StartAt != nil {
		updates["start_at"] = input.start
	}
	if input.EndAt != nil {
		updates["end_at"] = input.end
	}
	if err := database.DB.Model(&banner).Updates(updates).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal memperbarui poster"})
	}
	database.DB.First(&banner, banner.ID)
	return c.JSON(banner)
}

// ToggleBannerStatus — PUT /api/admin/banners/:id/toggle (Admin)
func ToggleBannerStatus(c *fiber.Ctx) error {
	var banner models.Banner
	if err := database.DB.First(&banner, c.Params("id")).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "Poster tidak ditemukan"})
	}
	active := !banner.IsActive
	if err := database.DB.Model(&models.Banner{}).Where("id = ?", banner.ID).Update("is_active", active).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal memperbarui status poster"})
	}
	banner.IsActive = active
	return c.JSON(banner)
}

// DeleteBanner — DELETE /api/admin/banners/:id (Admin)
func DeleteBanner(c *fiber.Ctx) error {
	var banner models.Banner
	if err := database.DB.First(&banner, c.Params("id")).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "Poster tidak ditemukan"})
	}
	if err := database.DB.Delete(&banner).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal menghapus poster"})
	}
	return c.JSON(fiber.Map{"message": "Poster berhasil dihapus"})
}

// ---------- Statistik tayang & klik ----------

func todayWIB() string { return time.Now().In(wib).Format("2006-01-02") }

// TrackBanners — POST /api/banners/track (publik, dibatasi per IP)
// Body: {"views": [id, ...]} saat poster terlihat di layar, atau {"click": id} saat diklik.
func TrackBanners(c *fiber.Ctx) error {
	var input struct {
		Views []uint `json:"views"`
		Click uint   `json:"click"`
	}
	if err := c.BodyParser(&input); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": "Input tidak valid"})
	}
	ids := make([]uint, 0, len(input.Views)+1)
	seen := map[uint]bool{}
	for _, id := range append(input.Views, input.Click) {
		if id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > 20 {
		return c.Status(400).JSON(fiber.Map{"message": "Daftar poster tidak valid"})
	}
	// Hanya poster yang memang ada & aktif yang dihitung
	var valid []uint
	database.DB.Model(&models.Banner{}).Where("id IN ? AND is_active = ?", ids, true).Pluck("id", &valid)
	ok := map[uint]bool{}
	for _, id := range valid {
		ok[id] = true
	}
	day := todayWIB()
	for _, id := range input.Views {
		if ok[id] && seen[id] {
			database.DB.Exec("INSERT INTO banner_stats (banner_id, day, views, clicks) VALUES (?, ?, 1, 0) ON DUPLICATE KEY UPDATE views = views + 1", id, day)
			seen[id] = false // satu kali per permintaan
		}
	}
	if input.Click > 0 && ok[input.Click] {
		database.DB.Exec("INSERT INTO banner_stats (banner_id, day, views, clicks) VALUES (?, ?, 0, 1) ON DUPLICATE KEY UPDATE clicks = clicks + 1", input.Click, day)
	}
	return c.SendStatus(204)
}

var dayPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// GetBannerStats — GET /api/admin/banners/stats?from=2026-12-01&to=2026-12-31[&banner_id=]
// Tanpa banner_id: total per poster. Dengan banner_id: rincian per hari.
func GetBannerStats(c *fiber.Ctx) error {
	to, from := c.Query("to"), c.Query("from")
	if !dayPattern.MatchString(to) {
		to = todayWIB()
	}
	if !dayPattern.MatchString(from) {
		from = time.Now().In(wib).AddDate(0, 0, -29).Format("2006-01-02")
	}
	if id := c.QueryInt("banner_id", 0); id > 0 {
		rows := make([]models.BannerStat, 0)
		database.DB.Where("banner_id = ? AND day BETWEEN ? AND ?", id, from, to).Order("day").Find(&rows)
		return c.JSON(fiber.Map{"from": from, "to": to, "days": rows})
	}
	type row struct {
		BannerID  uint   `json:"bannerId"`
		Title     string `json:"title"`
		Placement string `json:"placement"`
		Deleted   bool   `json:"deleted"`
		Views     int64  `json:"views"`
		Clicks    int64  `json:"clicks"`
	}
	rows := make([]row, 0)
	if err := database.DB.Raw(`SELECT s.banner_id, COALESCE(b.title, '(poster terhapus)') AS title, COALESCE(b.placement, '') AS placement,
		(b.deleted_at IS NOT NULL OR b.id IS NULL) AS deleted, SUM(s.views) AS views, SUM(s.clicks) AS clicks
		FROM banner_stats s LEFT JOIN banners b ON b.id = s.banner_id
		WHERE s.day BETWEEN ? AND ? GROUP BY s.banner_id, b.title, b.placement, b.deleted_at, b.id ORDER BY views DESC`, from, to).Scan(&rows).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal mengambil statistik poster"})
	}
	return c.JSON(fiber.Map{"from": from, "to": to, "banners": rows})
}
