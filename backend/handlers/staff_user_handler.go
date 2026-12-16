package handlers

import (
	"fmt"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"news-portal-backend/database"
	"news-portal-backend/models"

	"github.com/gofiber/fiber/v2"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var roleLabels = map[string]string{
	models.RoleAdmin:       "Admin",
	models.RoleEditor:      "Editor",
	models.RolePenulis:     "Penulis",
	models.RoleKontributor: "Kontributor",
	models.RoleUser:        "Pembaca",
}

type staffUserRow struct {
	ID           uint       `json:"id"`
	Name         string     `json:"name"`
	Email        string     `json:"email"`
	Role         string     `json:"role"`
	Suspended    bool       `json:"suspended"`
	CreatedAt    time.Time  `json:"createdAt"` // dikirim lengkap dengan zona waktu (server memakai UTC)
	LastLoginAt  *time.Time `json:"lastLoginAt"`
	ArticleCount int64      `json:"articleCount"`
}

// GetUsers — GET /api/admin/users?role=staff|admin|editor|penulis|user&q=&id=&page=&limit=
// Per halaman (bawaan 50, maks 200); jumlah seluruhnya di header X-Total-Count.
func GetUsers(c *fiber.Ctx) error {
	q := database.DB.Table("users").Where("users.deleted_at IS NULL")
	if id := c.QueryInt("id", 0); id > 0 {
		q = q.Where("users.id = ?", id)
	}
	switch role := c.Query("role"); role {
	case "", "all":
	case "staff":
		q = q.Where("users.role IN ?", []string{models.RoleAdmin, models.RoleEditor, models.RolePenulis, models.RoleKontributor})
	default:
		q = q.Where("users.role = ?", role)
	}
	if s := strings.TrimSpace(c.Query("q")); s != "" {
		like := "%" + s + "%"
		q = q.Where("(users.name LIKE ? OR users.email LIKE ?)", like, like)
	}
	limit := c.QueryInt("limit", 50)
	if limit < 1 || limit > 200 {
		limit = 50
	}
	page := c.QueryInt("page", 1)
	if page < 1 {
		page = 1
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal mengambil daftar pengguna."})
	}
	c.Set("X-Total-Count", strconv.FormatInt(total, 10))

	rows := make([]staffUserRow, 0)
	err := q.Session(&gorm.Session{}).Select(`users.id, users.name, users.email, users.role, users.suspended,
		users.created_at,
		users.last_login_at,
		(SELECT COUNT(*) FROM articles a WHERE a.author_id = users.id AND a.deleted_at IS NULL) AS article_count`).
		// tim redaksi di atas (urut nama); pembaca: pendaftar terbaru paling atas
		Order("FIELD(users.role, 'admin', 'editor', 'penulis', 'kontributor', 'user'), CASE WHEN users.role = 'user' THEN users.created_at END DESC, users.name").
		Limit(limit).Offset((page - 1) * limit).
		Scan(&rows).Error
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal mengambil daftar pengguna."})
	}
	return c.JSON(rows)
}

type userInput struct {
	Name      string `json:"name"`
	Email     string `json:"email"`
	Password  string `json:"password"`
	Role      string `json:"role"`
	Suspended *bool  `json:"suspended"`
}

func validEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && strings.Contains(s, ".")
}

// CreateUser — POST /api/admin/users (Admin): tambah akun redaksi/pembaca
func CreateUser(c *fiber.Ctx) error {
	var in userInput
	if err := c.BodyParser(&in); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": "Input tidak valid."})
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if in.Role == "" {
		in.Role = models.RolePenulis
	}
	switch {
	case len([]rune(in.Name)) < 2 || len([]rune(in.Name)) > 100:
		return c.Status(400).JSON(fiber.Map{"message": "Nama wajib diisi (2–100 karakter)."})
	case !validEmail(in.Email):
		return c.Status(400).JSON(fiber.Map{"message": "Alamat email tidak valid."})
	case len(in.Password) < 8:
		return c.Status(400).JSON(fiber.Map{"message": "Password minimal 8 karakter."})
	case roleLabels[in.Role] == "":
		return c.Status(400).JSON(fiber.Map{"message": "Peran tidak dikenal."})
	}
	var count int64
	database.DB.Unscoped().Model(&models.User{}).Where("email = ?", in.Email).Count(&count)
	if count > 0 {
		return c.Status(409).JSON(fiber.Map{"message": "Email sudah dipakai akun lain."})
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), 10)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal memproses password."})
	}
	user := models.User{Name: in.Name, Email: in.Email, Password: string(hash), Role: in.Role}
	if err := database.DB.Create(&user).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal membuat akun."})
	}
	logActivity(c, "tambah", "pengguna", user.ID, user.Name, fmt.Sprintf("Akun baru %s sebagai %s", user.Email, roleLabels[user.Role]))
	return c.Status(201).JSON(fiber.Map{"id": user.ID, "name": user.Name, "email": user.Email, "role": user.Role, "suspended": false})
}

// UpdateUser — PUT /api/admin/users/:id (Admin): ubah nama/email/peran, nonaktifkan, atau reset password
func UpdateUser(c *fiber.Ctx) error {
	me := currentClaims(c)
	var user models.User
	if err := database.DB.First(&user, c.Params("id")).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "Pengguna tidak ditemukan."})
	}
	var in userInput
	if err := c.BodyParser(&in); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": "Input tidak valid."})
	}

	updates := map[string]interface{}{}
	var changes []string
	if name := strings.TrimSpace(in.Name); name != "" && name != user.Name {
		if len([]rune(name)) < 2 || len([]rune(name)) > 100 {
			return c.Status(400).JSON(fiber.Map{"message": "Nama 2–100 karakter."})
		}
		updates["name"] = name
		changes = append(changes, fmt.Sprintf("nama: %s → %s", user.Name, name))
	}
	if email := strings.ToLower(strings.TrimSpace(in.Email)); email != "" && email != user.Email {
		if !validEmail(email) {
			return c.Status(400).JSON(fiber.Map{"message": "Alamat email tidak valid."})
		}
		var count int64
		database.DB.Unscoped().Model(&models.User{}).Where("email = ? AND id <> ?", email, user.ID).Count(&count)
		if count > 0 {
			return c.Status(409).JSON(fiber.Map{"message": "Email sudah dipakai akun lain."})
		}
		updates["email"] = email
		changes = append(changes, fmt.Sprintf("email: %s → %s", user.Email, email))
	}

	removesAdmin := false
	if in.Role != "" && in.Role != user.Role {
		if roleLabels[in.Role] == "" {
			return c.Status(400).JSON(fiber.Map{"message": "Peran tidak dikenal."})
		}
		if user.ID == me.UserID {
			return c.Status(400).JSON(fiber.Map{"message": "Anda tidak dapat mengubah peran akun sendiri."})
		}
		updates["role"] = in.Role
		changes = append(changes, fmt.Sprintf("peran: %s → %s", roleLabels[user.Role], roleLabels[in.Role]))
		removesAdmin = user.Role == models.RoleAdmin
	}
	if in.Suspended != nil && *in.Suspended != user.Suspended {
		if user.ID == me.UserID {
			return c.Status(400).JSON(fiber.Map{"message": "Anda tidak dapat menonaktifkan akun sendiri."})
		}
		updates["suspended"] = *in.Suspended
		if *in.Suspended {
			changes = append(changes, "akun dinonaktifkan")
			removesAdmin = removesAdmin || user.Role == models.RoleAdmin
		} else {
			changes = append(changes, "akun diaktifkan kembali")
		}
	}
	if removesAdmin {
		var admins int64
		database.DB.Model(&models.User{}).Where("role = ? AND suspended = ? AND id <> ?", models.RoleAdmin, false, user.ID).Count(&admins)
		if admins == 0 {
			return c.Status(400).JSON(fiber.Map{"message": "Harus ada minimal satu admin aktif."})
		}
	}
	if in.Password != "" {
		if len(in.Password) < 8 {
			return c.Status(400).JSON(fiber.Map{"message": "Password minimal 8 karakter."})
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), 10)
		if err != nil {
			return c.Status(500).JSON(fiber.Map{"message": "Gagal memproses password."})
		}
		updates["password"] = string(hash)
		changes = append(changes, "password direset oleh admin")
	}

	if len(updates) == 0 {
		return c.JSON(fiber.Map{"id": user.ID, "name": user.Name, "email": user.Email, "role": user.Role, "suspended": user.Suspended})
	}
	if err := database.DB.Model(&models.User{}).Where("id = ?", user.ID).Updates(updates).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal memperbarui pengguna."})
	}
	database.DB.First(&user, user.ID)
	logActivity(c, "ubah", "pengguna", user.ID, user.Name, strings.Join(changes, "; "))
	return c.JSON(fiber.Map{"id": user.ID, "name": user.Name, "email": user.Email, "role": user.Role, "suspended": user.Suspended})
}

// DeleteUser — DELETE /api/admin/users/:id (Admin): hapus akun permanen.
// Berita tulisannya tetap ada (nama penulis tersimpan di berita), komentar tetap tampil,
// pendaftaran event tetap tercatat. Bookmark, riwayat baca, notifikasi, suka komentar, dan pendaftaran kontributornya ikut dihapus.
// Email yang sama bisa dipakai mendaftar lagi.
func DeleteUser(c *fiber.Ctx) error {
	me := currentClaims(c)
	var user models.User
	if err := database.DB.First(&user, c.Params("id")).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "Pengguna tidak ditemukan."})
	}
	if user.ID == me.UserID {
		return c.Status(400).JSON(fiber.Map{"message": "Anda tidak dapat menghapus akun sendiri."})
	}
	if user.Role == models.RoleAdmin && !user.Suspended {
		var admins int64
		database.DB.Model(&models.User{}).Where("role = ? AND suspended = ? AND id <> ?", models.RoleAdmin, false, user.ID).Count(&admins)
		if admins == 0 {
			return c.Status(400).JSON(fiber.Map{"message": "Harus ada minimal satu admin aktif."})
		}
	}
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		for _, m := range []interface{}{&models.Bookmark{}, &models.ReadingHistory{}, &models.Notification{}, &models.CommentLike{}, &models.ContributorApplication{}} {
			if err := tx.Unscoped().Where("user_id = ?", user.ID).Delete(m).Error; err != nil {
				return err
			}
		}
		return tx.Unscoped().Delete(&models.User{}, user.ID).Error
	})
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal menghapus akun."})
	}
	logActivity(c, "hapus", "pengguna", user.ID, user.Name, fmt.Sprintf("Akun %s (%s) dihapus", user.Email, roleLabels[user.Role]))
	return c.JSON(fiber.Map{"message": "Akun dihapus.", "id": user.ID})
}
