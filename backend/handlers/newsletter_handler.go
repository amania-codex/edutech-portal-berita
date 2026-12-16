package handlers

import (
	"net/url"
	"strings"
	"time"

	"news-portal-backend/database"
	"news-portal-backend/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// validSubscriber — panjang sesuai kolom dan domainnya bertitik (a.b@contoh tidak bisa dikirimi).
func validSubscriber(email string) bool {
	return validEmail(email) && len(email) <= 150 && strings.Contains(email[strings.LastIndex(email, "@"):], ".")
}

// confirmWait — jeda sebelum email konfirmasi boleh diminta lagi: 10 menit, lalu berlipat
// sampai 24 jam, agar formulir tidak bisa dipakai membanjiri inbox orang lain.
func confirmWait(count int) time.Duration {
	if count > 8 {
		count = 8
	}
	if count < 1 {
		count = 1
	}
	return min(10*time.Minute<<(count-1), 24*time.Hour)
}

// Subscribe — POST /api/newsletter {email}
// Jawabannya sama untuk alamat baru maupun lama, jadi tidak membocorkan siapa yang berlangganan.
func Subscribe(c *fiber.Ctx) error {
	var input struct {
		Email string `json:"email"`
	}
	if err := c.BodyParser(&input); err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Format tidak valid."})
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	if !validSubscriber(email) {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Alamat email tidak valid."})
	}
	sub := models.NewsletterSubscriber{Email: email, Token: randomHex(24)}
	res := database.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&sub)
	if res.Error != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "Gagal menyimpan. Silakan coba lagi."})
	}
	if res.RowsAffected == 0 {
		// Sudah pernah mendaftar tetapi belum konfirmasi: kirim ulang emailnya
		var old models.NewsletterSubscriber
		if database.DB.Where("email = ?", email).First(&old).Error == nil && old.ConfirmedAt == nil &&
			(old.ConfirmSentAt == nil || time.Since(*old.ConfirmSentAt) > confirmWait(old.ConfirmCount)) {
			database.DB.Model(&old).Updates(map[string]interface{}{"confirm_sent_at": nil, "fail_count": 0})
		}
	}
	if !mailConfigured() {
		return c.JSON(fiber.Map{"success": true, "message": "Terima kasih! Email Anda telah terdaftar."})
	}
	wakeNewsletter()
	return c.JSON(fiber.Map{"success": true, "message": "Terima kasih! Buka email Anda dan tekan tombol konfirmasi. Bila belum terlihat, periksa folder Spam atau Promosi."})
}

// newsletterToken membaca token dari ?token= (tombol berhenti di aplikasi email) atau isi JSON.
func newsletterToken(c *fiber.Ctx) string {
	if t := c.Query("token"); t != "" {
		return t
	}
	var input struct {
		Token string `json:"token"`
	}
	_ = c.BodyParser(&input)
	return input.Token
}

// ConfirmSubscription — POST /api/newsletter/konfirmasi {token}
func ConfirmSubscription(c *fiber.Ctx) error {
	token := newsletterToken(c)
	var sub models.NewsletterSubscriber
	if len(token) < 32 || database.DB.Where("token = ?", token).First(&sub).Error != nil {
		return c.Status(404).JSON(fiber.Map{"success": false, "error": "Tautan tidak berlaku lagi. Silakan daftar ulang di beranda."})
	}
	if sub.ConfirmedAt == nil {
		database.DB.Model(&sub).Updates(map[string]interface{}{"confirmed_at": time.Now(), "fail_count": 0, "retry_at": nil})
		wakeNewsletter() // edisi pertama dikirim saat itu juga
	}
	return c.JSON(fiber.Map{"success": true, "message": "Langganan Anda sudah aktif.", "email": sub.Email})
}

// Unsubscribe — POST /api/newsletter/berhenti (?token= atau {token})
// Alamat langsung dihapus. Token yang sudah tidak ada tetap dijawab berhasil.
func Unsubscribe(c *fiber.Ctx) error {
	token := newsletterToken(c)
	if len(token) < 32 {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Tautan tidak lengkap."})
	}
	if err := database.DB.Where("token = ?", token).Delete(&models.NewsletterSubscriber{}).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "Gagal memproses. Silakan coba lagi."})
	}
	return c.JSON(fiber.Map{"success": true, "message": "Anda sudah berhenti berlangganan."})
}

// UnsubscribePage — GET /api/newsletter/berhenti: aplikasi email yang membuka alamat ini sebagai
// tautan biasa diarahkan ke halaman bertombol (GET tidak menghapus apa pun).
func UnsubscribePage(c *fiber.Ctx) error {
	return c.Redirect(newsletterLink("berhenti", url.QueryEscape(c.Query("token"))))
}

// accountSubscription — langganan dengan alamat email akun yang sedang masuk.
func accountSubscription(c *fiber.Ctx) (email string, sub models.NewsletterSubscriber, err error) {
	var user models.User
	if err = database.DB.Select("id", "email").First(&user, c.Locals("user").(*Claims).UserID).Error; err != nil {
		return
	}
	email = strings.ToLower(user.Email)
	err = database.DB.Where("email = ?", email).Limit(1).Find(&sub).Error
	return
}

// GetMyNewsletter — GET /api/user/newsletter → {email, status: aktif | menunggu | tidak}
func GetMyNewsletter(c *fiber.Ctx) error {
	email, sub, err := accountSubscription(c)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "Gagal memuat langganan."})
	}
	status := "tidak"
	if sub.ConfirmedAt != nil {
		status = "aktif"
	} else if sub.ID != 0 && mailConfigured() {
		status = "menunggu"
	}
	return c.JSON(fiber.Map{"email": email, "status": status})
}

// DeleteMyNewsletter — DELETE /api/user/newsletter: berhenti berlangganan dari akun
func DeleteMyNewsletter(c *fiber.Ctx) error {
	_, sub, err := accountSubscription(c)
	if err == nil && sub.ID != 0 {
		err = database.DB.Delete(&sub).Error
	}
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "Gagal memproses. Silakan coba lagi."})
	}
	return c.JSON(fiber.Map{"success": true, "message": "Anda sudah berhenti berlangganan."})
}

// GetSubscribers — GET /api/admin/newsletter (admin)
func GetSubscribers(c *fiber.Ctx) error {
	subs := make([]models.NewsletterSubscriber, 0)
	if err := database.DB.Order("created_at desc").Find(&subs).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal mengambil data pelanggan."})
	}
	return c.JSON(subs)
}

// GetNewsletterStatus — GET /api/admin/newsletter/status (admin)
func GetNewsletterStatus(c *fiber.Ctx) error {
	var active, pending, received int64
	q := func() *gorm.DB { return database.DB.Model(&models.NewsletterSubscriber{}) }
	q().Where("confirmed_at IS NOT NULL").Count(&active)
	q().Where("confirmed_at IS NULL").Count(&pending)
	q().Where("last_edition = ?", time.Now().In(wib).Format(editionFormat)).Count(&received)
	return c.JSON(fiber.Map{
		"configured": mailConfigured(), "from": loadMailConfig().From, "hour": newsletterHour(),
		"active": active, "pending": pending, "receivedToday": received, "lastError": newsletterLastError(),
	})
}

// TestNewsletter — POST /api/admin/newsletter/uji {email} (admin)
// Mengirim contoh edisi ke satu alamat dan menampilkan alasan bila gagal.
func TestNewsletter(c *fiber.Ctx) error {
	var input struct {
		Email string `json:"email"`
	}
	if err := c.BodyParser(&input); err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Format tidak valid."})
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	if !validSubscriber(email) {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Alamat email tidak valid."})
	}
	if !mailConfigured() {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Pengirim email belum diatur. Isi SMTP_HOST, SMTP_USER, dan SMTP_PASSWORD di backend/.env lalu nyalakan ulang backend."})
	}
	articles := editionArticles(time.Now(), true)
	if len(articles) == 0 {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Belum ada berita terbit untuk dikirim."})
	}
	m, err := editionMail(models.NewsletterSubscriber{Email: email}, articles, time.Now())
	if err == nil {
		err = sendMail(m)
	}
	if err != nil {
		return c.Status(502).JSON(fiber.Map{"success": false, "error": "Email gagal dikirim: " + mailErrorHint(err)})
	}
	return c.JSON(fiber.Map{"success": true, "message": "Email uji terkirim ke " + email + "."})
}
