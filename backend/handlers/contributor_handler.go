package handlers

import (
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"news-portal-backend/database"
	"news-portal-backend/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Kontributor: pembaca mendaftar lewat /kontributor, admin menyetujui di dashboard,
// lalu akunnya langsung bisa menulis. Tulisannya tetap terbit lewat persetujuan editor/admin.

var contributorKinds = map[string]string{
	"humas":     "Humas Kampus",
	"dosen":     "Dosen",
	"mahasiswa": "Mahasiswa",
	"media":     "Media Kampus",
}

var (
	nonDigit     = regexp.MustCompile(`\D`)
	phoneAllowed = regexp.MustCompile(`^[0-9+()\-.\s]+$`)
)

// normalizePhone menyeragamkan nomor WhatsApp menjadi kode negara tanpa "+" (0812… → 62812…),
// bentuk yang dipakai tautan wa.me. Hasil kosong berarti nomornya tidak masuk akal.
func normalizePhone(s string) string {
	s = strings.TrimSpace(s)
	if !phoneAllowed.MatchString(s) {
		return ""
	}
	d := nonDigit.ReplaceAllString(s, "")
	switch {
	case strings.HasPrefix(s, "+"):
	case strings.HasPrefix(d, "0"):
		d = "62" + strings.TrimLeft(d, "0")
	case strings.HasPrefix(d, "8"):
		d = "62" + d
	}
	// +62 0812… juga sering ditulis orang
	if strings.HasPrefix(d, "620") {
		d = "62" + strings.TrimLeft(d[2:], "0")
	}
	if strings.HasPrefix(d, "62") && (!strings.HasPrefix(d, "628") || len(d) < 11 || len(d) > 15) {
		return ""
	}
	if len(d) < 9 || len(d) > 15 {
		return ""
	}
	return d
}

type contributorInput struct {
	Phone     string `json:"phone"`
	Campus    string `json:"campus"`
	Unit      string `json:"unit"`
	Kind      string `json:"kind"`
	Reason    string `json:"reason"`
	SampleURL string `json:"sampleUrl"`
}

func (in *contributorInput) validate() string {
	in.Campus = strings.Join(strings.Fields(in.Campus), " ")
	in.Unit = strings.Join(strings.Fields(in.Unit), " ")
	in.Reason = strings.TrimSpace(in.Reason)
	in.SampleURL = strings.TrimSpace(in.SampleURL)
	in.Phone = normalizePhone(in.Phone)
	n := func(s string) int { return len([]rune(s)) }
	link := strings.ToLower(in.SampleURL)
	switch {
	case in.Phone == "":
		return "Nomor WhatsApp tidak valid. Contoh: 0812 3456 7890."
	case n(in.Campus) < 3 || n(in.Campus) > 150:
		return "Nama kampus wajib diisi (3–150 karakter)."
	case contributorKinds[in.Kind] == "":
		return "Pilih peran Anda di kampus."
	case n(in.Unit) > 150:
		return "Jurusan/unit maksimal 150 karakter."
	case n(in.Reason) > 1000:
		return "Cerita singkat maksimal 1.000 karakter."
	case n(in.SampleURL) > 500 || (link != "" && !strings.HasPrefix(link, "https://") && !strings.HasPrefix(link, "http://")):
		return "Tautan contoh tulisan harus diawali https://"
	}
	return ""
}

// ApplyContributor — POST /api/contributors/apply (pengguna yang sudah masuk)
func ApplyContributor(c *fiber.Ctx) error {
	claims := currentClaims(c)
	if models.IsStaffRole(claims.Role) {
		return c.Status(409).JSON(fiber.Map{"message": "Akun Anda sudah bisa menulis berita lewat dashboard."})
	}
	var in contributorInput
	if err := c.BodyParser(&in); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": "Input tidak valid."})
	}
	if msg := in.validate(); msg != "" {
		return c.Status(400).JSON(fiber.Map{"message": msg})
	}

	var old models.ContributorApplication
	database.DB.Where("user_id = ?", claims.UserID).Limit(1).Find(&old)
	// Masih menunggu: cukup perbarui isiannya, admin tidak diberi tahu dua kali
	waiting := old.ID > 0 && old.Status == models.ContributorBaru
	now := time.Now()
	row := models.ContributorApplication{
		UserID: claims.UserID, AppliedAt: now, Phone: in.Phone, Campus: in.Campus, Unit: in.Unit,
		Kind: in.Kind, Reason: in.Reason, SampleURL: in.SampleURL, Status: models.ContributorBaru,
	}
	if waiting {
		row.AppliedAt = old.AppliedAt
	}
	// Kunci unik user_id: dua klik beruntun tidak membuat dua pendaftaran
	err := database.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"updated_at", "applied_at", "phone", "campus", "unit", "kind", "reason", "sample_url", "status", "note", "reviewed_by", "reviewed_at"}),
	}).Create(&row).Error
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Pendaftaran gagal disimpan. Coba lagi."})
	}
	if !waiting {
		var admins []uint
		database.DB.Model(&models.User{}).Where("role = ? AND suspended = ?", models.RoleAdmin, false).Pluck("id", &admins)
		for _, id := range admins {
			CreateSystemNotification(id, fmt.Sprintf("Pendaftaran kontributor baru: %s (%s, %s). Periksa di Dashboard → Kontributor.", claims.Name, contributorKinds[in.Kind], in.Campus), "")
		}
	}
	var saved models.ContributorApplication
	database.DB.Where("user_id = ?", claims.UserID).First(&saved)
	return c.Status(201).JSON(fiber.Map{"message": "Pendaftaran terkirim.", "application": saved})
}

// GetMyContributor — GET /api/contributors/me (status pendaftaran sendiri; application null bila belum pernah)
func GetMyContributor(c *fiber.Ctx) error {
	claims := currentClaims(c)
	out := fiber.Map{"role": claims.Role, "canWrite": models.IsStaffRole(claims.Role), "application": nil}
	var row models.ContributorApplication
	if database.DB.Where("user_id = ?", claims.UserID).Limit(1).Find(&row); row.ID > 0 {
		out["application"] = row
	}
	return c.JSON(out)
}

// monthRange membaca "2026-12" (WIB); kosong = bulan ini.
func monthRange(s string) (from, to time.Time, err error) {
	if s == "" {
		now := time.Now().In(wib)
		from = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, wib)
	} else if from, err = time.ParseInLocation("2006-01", s, wib); err != nil {
		return
	}
	return from, from.AddDate(0, 1, 0), nil
}

type contributorRank struct {
	Rank     int    `json:"rank"`
	Name     string `json:"name"`
	Avatar   string `json:"avatar"`
	Campus   string `json:"campus"`
	Articles int64  `json:"articles"`
	Views    int64  `json:"views"`
}

// GetTopContributors — GET /api/contributors/top?bulan=2026-12&limit=10 (publik)
// Kontributor teraktif: berita TERBIT terbanyak pada bulan itu; bila sama, yang paling banyak dibaca.
func GetTopContributors(c *fiber.Ctx) error {
	from, to, err := monthRange(c.Query("bulan"))
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"message": "Bulan tidak valid. Contoh: 2026-12."})
	}
	limit := c.QueryInt("limit", 10)
	if limit < 1 || limit > 50 {
		limit = 10
	}
	rows := make([]contributorRank, 0)
	err = database.DB.Table("articles a").
		Select("u.name, u.avatar, COALESCE(MAX(ca.campus), '') AS campus, COUNT(*) AS articles, COALESCE(SUM(a.view_count), 0) AS views").
		Joins("JOIN users u ON u.id = a.author_id AND u.deleted_at IS NULL AND u.suspended = 0 AND u.role = ?", models.RoleKontributor).
		Joins("LEFT JOIN contributor_applications ca ON ca.user_id = u.id").
		Where("a.deleted_at IS NULL AND a.is_published = 1 AND a.created_at >= ? AND a.created_at < ?", from, to).
		Group("u.id, u.name, u.avatar").
		Order("articles DESC, views DESC, MAX(a.created_at) ASC").
		Limit(limit).Scan(&rows).Error
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal mengambil peringkat kontributor."})
	}
	for i := range rows {
		rows[i].Rank = i + 1
	}
	var active int64
	database.DB.Model(&models.User{}).Where("role = ? AND suspended = ?", models.RoleKontributor, false).Count(&active)
	return c.JSON(fiber.Map{
		"month": from.Format("2006-01"),
		"label": bulan[from.Month()] + " " + strconv.Itoa(from.Year()),
		"total": active,
		"data":  rows,
	})
}

type contributorRow struct {
	models.ContributorApplication
	Name         string `json:"name"`
	Email        string `json:"email"`
	Role         string `json:"role"`
	Suspended    bool   `json:"suspended"`
	ReviewerName string `json:"reviewerName"`
	ArticleCount int64  `json:"articleCount"`
}

// GetContributorApplications — GET /api/admin/contributors?status=&q=&page= (Admin), 50 per halaman
func GetContributorApplications(c *fiber.Ctx) error {
	q := database.DB.Table("contributor_applications ca").Joins("JOIN users u ON u.id = ca.user_id AND u.deleted_at IS NULL")
	if s := strings.TrimSpace(c.Query("q")); s != "" {
		like := "%" + s + "%"
		q = q.Where("(u.name LIKE ? OR u.email LIKE ? OR ca.campus LIKE ? OR ca.phone LIKE ?)", like, like, like, like)
	}
	counts := map[string]int64{models.ContributorBaru: 0, models.ContributorDisetujui: 0, models.ContributorDitolak: 0}
	var perStatus []struct {
		Status string
		N      int64
	}
	if err := q.Session(&gorm.Session{}).Select("ca.status, COUNT(*) AS n").Group("ca.status").Scan(&perStatus).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal mengambil pendaftaran kontributor."})
	}
	var total int64
	status := c.Query("status")
	for _, r := range perStatus {
		counts[r.Status] = r.N
		if status == "" || status == r.Status {
			total += r.N
		}
	}
	if status != "" {
		q = q.Where("ca.status = ?", status)
	}
	page := c.QueryInt("page", 1)
	if page < 1 {
		page = 1
	}
	rows := make([]contributorRow, 0)
	err := q.Session(&gorm.Session{}).Select(`ca.*, u.name, u.email, u.role, u.suspended,
		COALESCE((SELECT r.name FROM users r WHERE r.id = ca.reviewed_by), '') AS reviewer_name,
		(SELECT COUNT(*) FROM articles a WHERE a.author_id = u.id AND a.is_published = 1 AND a.deleted_at IS NULL) AS article_count`).
		// yang menunggu keputusan di atas, terlama dulu; sisanya terbaru dulu
		Order("ca.status = 'baru' DESC, CASE WHEN ca.status = 'baru' THEN ca.applied_at END ASC, ca.reviewed_at DESC, ca.id DESC").
		Limit(50).Offset((page - 1) * 50).Scan(&rows).Error
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal mengambil pendaftaran kontributor."})
	}
	return c.JSON(fiber.Map{"data": rows, "counts": counts, "total": total, "page": page, "pages": (total + 49) / 50})
}

// ReviewContributor — PUT /api/admin/contributors/:id {status: disetujui|ditolak, note} (Admin)
// Disetujui: akun pembaca langsung menjadi kontributor, berlaku pada permintaan berikutnya tanpa masuk ulang.
func ReviewContributor(c *fiber.Ctx) error {
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := c.BodyParser(&in); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": "Input tidak valid."})
	}
	in.Note = strings.TrimSpace(in.Note)
	switch {
	case in.Status != models.ContributorDisetujui && in.Status != models.ContributorDitolak:
		return c.Status(400).JSON(fiber.Map{"message": "Keputusan harus disetujui atau ditolak."})
	case in.Status == models.ContributorDitolak && len([]rune(in.Note)) < 3:
		return c.Status(400).JSON(fiber.Map{"message": "Tulis alasan penolakan supaya pendaftar tahu apa yang perlu diperbaiki."})
	case len([]rune(in.Note)) > 500:
		return c.Status(400).JSON(fiber.Map{"message": "Alasan maksimal 500 karakter."})
	}
	var row models.ContributorApplication
	if err := database.DB.First(&row, c.Params("id")).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "Pendaftaran tidak ditemukan."})
	}
	var user models.User
	if err := database.DB.First(&user, row.UserID).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "Akun pendaftar sudah tidak ada."})
	}
	if row.Status == models.ContributorDisetujui {
		return c.Status(409).JSON(fiber.Map{"message": "Pendaftaran ini sudah disetujui. Untuk mencabut hak menulis, ubah perannya di Tim Redaksi."})
	}
	if row.Status == in.Status {
		return c.Status(409).JSON(fiber.Map{"message": "Pendaftaran ini sudah ditolak."})
	}

	me := currentClaims(c)
	now := time.Now()
	taken := false
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		// status lama ikut dicocokkan: dua admin yang menekan tombol bersamaan tidak saling menimpa
		res := tx.Model(&models.ContributorApplication{}).Where("id = ? AND status = ?", row.ID, row.Status).
			Updates(map[string]interface{}{"status": in.Status, "note": in.Note, "reviewed_by": me.UserID, "reviewed_at": now})
		if res.Error != nil {
			return res.Error
		}
		if taken = res.RowsAffected == 0; taken || in.Status != models.ContributorDisetujui {
			return nil
		}
		// hanya pembaca yang dinaikkan; penulis/editor/admin tidak diturunkan
		return tx.Model(&models.User{}).Where("id = ? AND role = ?", user.ID, models.RoleUser).Update("role", models.RoleKontributor).Error
	})
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal menyimpan keputusan."})
	}
	if taken {
		return c.Status(409).JSON(fiber.Map{"message": "Pendaftaran ini baru saja diputuskan admin lain. Muat ulang halaman."})
	}

	mail := mailView{Title: "Pendaftaran kontributor disetujui", Button: "Tulis berita pertama", ButtonURL: frontendURL() + "/dashboard/news/create",
		Intro: fmt.Sprintf("Halo %s, selamat bergabung! Akun Anda sekarang Kontributor Berita Kampus untuk %s. Masuk dengan akun yang sama, tulis beritanya, lalu kirim. Redaksi memeriksa dulu sebelum terbit.", user.Name, row.Campus),
		Note:  "Email ini dikirim karena Anda mendaftar sebagai kontributor di EduTechID.com."}
	message, action := "Selamat! Anda sekarang Kontributor EduTechID.com. Buka Dashboard untuk menulis berita kampus Anda.", "setujui"
	if in.Status == models.ContributorDitolak {
		message, action = "Pendaftaran kontributor Anda belum bisa diterima: "+in.Note+" Anda boleh memperbaiki isian dan mendaftar lagi di halaman Kontributor.", "tolak"
		mail.Title = "Pendaftaran kontributor belum diterima"
		mail.Intro = fmt.Sprintf("Halo %s, terima kasih sudah mendaftar. Pendaftaran Anda belum bisa kami terima. Catatan redaksi: %s", user.Name, in.Note)
		mail.Button, mail.ButtonURL = "Perbaiki dan daftar lagi", frontendURL()+"/kontributor"
	}
	CreateSystemNotification(user.ID, message, "")
	logActivity(c, action, "pengguna", user.ID, user.Name, fmt.Sprintf("Pendaftaran kontributor dari %s %s%s", row.Campus, in.Status, map[bool]string{true: ": " + in.Note}[in.Note != ""]))
	if mailConfigured() {
		go sendContributorMail(user.Email, mail)
	}
	return c.JSON(fiber.Map{"message": "Keputusan tersimpan.", "status": in.Status, "emailed": mailConfigured()})
}

func sendContributorMail(to string, v mailView) {
	html, text, err := renderMail(v)
	if err == nil {
		err = sendMail(mailMessage{To: to, Subject: v.Title, HTML: html, Text: text})
	}
	if err != nil {
		log.Printf("Email keputusan kontributor gagal terkirim: %v", err)
	}
}
