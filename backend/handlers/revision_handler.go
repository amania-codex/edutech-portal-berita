package handlers

import (
	"news-portal-backend/database"
	"news-portal-backend/models"

	"github.com/gofiber/fiber/v2"
)

const maxRevisionsPerArticle = 50

// Kolom yang perubahan isinya membuat versi baru (bukan sekadar status/unggulan)
var revisionFields = map[string]bool{"title": true, "content": true, "excerpt": true, "image_url": true, "category": true, "tags": true, "author": true}

func saveRevision(a *models.Article, userID uint, userName, note string) {
	rev := models.ArticleRevision{
		ArticleID: a.ID, UserID: userID, UserName: userName, Note: truncate(note, 255),
		Title: a.Title, Excerpt: a.Excerpt, Content: a.Content, ImageURL: a.ImageURL,
		Category: a.Category, Tags: a.Tags, Author: a.Author,
	}
	if database.DB.Create(&rev).Error != nil {
		return
	}
	// Simpan paling banyak 50 versi terakhir per berita
	var old []uint
	database.DB.Model(&models.ArticleRevision{}).Where("article_id = ?", a.ID).Order("id desc").Offset(maxRevisionsPerArticle).Limit(10000).Pluck("id", &old) // MySQL: OFFSET wajib bersama LIMIT
	if len(old) > 0 {
		database.DB.Where("id IN ?", old).Delete(&models.ArticleRevision{})
	}
}

// ensureBaseRevision: berita lama (mis. arsip) belum punya versi; simpan isi sebelum perubahan pertama
func ensureBaseRevision(a *models.Article) {
	var n int64
	database.DB.Model(&models.ArticleRevision{}).Where("article_id = ?", a.ID).Count(&n)
	if n == 0 {
		name := a.UpdatedByName
		if name == "" {
			name = a.Author
		}
		saveRevision(a, a.UpdatedByID, name, "Isi sebelum perubahan pertama")
	}
}

func articleForRevisions(c *fiber.Ctx) (*models.Article, error) {
	var article models.Article
	if err := database.DB.First(&article, c.Params("id")).Error; err != nil {
		return nil, c.Status(404).JSON(fiber.Map{"success": false, "error": "Berita tidak ditemukan."})
	}
	if !canViewArticle(currentClaims(c), &article) {
		return nil, c.Status(403).JSON(fiber.Map{"success": false, "error": "Anda tidak dapat melihat riwayat berita ini."})
	}
	return &article, nil
}

// GetRevisions — GET /api/news/:id/revisions (tanpa isi lengkap)
func GetRevisions(c *fiber.Ctx) error {
	article, resp := articleForRevisions(c)
	if article == nil {
		return resp
	}
	revs := make([]models.ArticleRevision, 0)
	database.DB.Select("id", "article_id", "created_at", "user_id", "user_name", "note", "title", "image_url", "category", "tags", "author").
		Where("article_id = ?", article.ID).Order("id desc").Find(&revs)
	return c.JSON(revs)
}

// GetRevision — GET /api/news/:id/revisions/:rid (lengkap dengan isi)
func GetRevision(c *fiber.Ctx) error {
	article, resp := articleForRevisions(c)
	if article == nil {
		return resp
	}
	var rev models.ArticleRevision
	if err := database.DB.Where("id = ? AND article_id = ?", c.Params("rid"), article.ID).First(&rev).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"success": false, "error": "Versi tidak ditemukan."})
	}
	return c.JSON(rev)
}

// RestoreRevision — POST /api/news/:id/revisions/:rid/restore
func RestoreRevision(c *fiber.Ctx) error {
	var article models.Article
	if err := database.DB.First(&article, c.Params("id")).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"success": false, "error": "Berita tidak ditemukan."})
	}
	claims := currentClaims(c)
	if !canEditArticle(claims, &article) {
		return c.Status(403).JSON(fiber.Map{"success": false, "error": editDeniedMessage(claims, &article, "mengubah")})
	}
	var rev models.ArticleRevision
	if err := database.DB.Where("id = ? AND article_id = ?", c.Params("rid"), article.ID).First(&rev).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"success": false, "error": "Versi tidak ditemukan."})
	}
	ensureBaseRevision(&article)
	content := sanitizeContent(rev.Content)
	updates := map[string]interface{}{
		"title": rev.Title, "content": content, "excerpt": rev.Excerpt, "image_url": rev.ImageURL,
		"category": rev.Category, "category_slug": categorySlugFor(rev.Category), "tags": rev.Tags,
		"read_time": estimateReadTime(content), "updated_by_id": claims.UserID, "updated_by_name": claims.Name,
	}
	// Penulis/kontributor tidak bisa memakai nama orang lain lewat versi lama
	if canManageAllNews(claims) {
		updates["author"] = rev.Author
	}
	oldCategory := article.CategorySlug
	if err := database.DB.Model(&models.Article{}).Where("id = ?", article.ID).Updates(updates).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "Gagal mengembalikan versi."})
	}
	syncArticleCategory(article.ID, oldCategory, categorySlugFor(rev.Category))
	article = reloadArticle(article.ID)
	note := "Dikembalikan ke versi " + rev.CreatedAt.In(wib).Format("02/01/2006 15:04") + " (" + rev.UserName + ")"
	saveRevision(&article, claims.UserID, claims.Name, note)
	logActivity(c, "pulihkan", "berita", article.ID, article.Title, note)
	return c.JSON(fiber.Map{"success": true, "data": article})
}

// reloadArticle membaca ulang berita ke struct baru, agar kolom yang dikosongkan (NULL)
// tidak tersisa dari nilai lama.
func reloadArticle(id uint) models.Article {
	var fresh models.Article
	database.DB.First(&fresh, id)
	return fresh
}
