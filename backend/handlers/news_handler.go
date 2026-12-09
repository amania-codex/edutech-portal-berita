package handlers

import (
	"fmt"
	"html"
	"news-portal-backend/database"
	"news-portal-backend/models"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
)

// optionalClaims — data login dari cookie/Bearer pada rute publik (nil bila tidak login).
func optionalClaims(c *fiber.Ctx) *Claims {
	if claims, ok := c.Locals("user").(*Claims); ok && claims != nil {
		return claims
	}
	tokenString := c.Cookies("auth_token")
	if tokenString == "" {
		if authHeader := c.Get("Authorization"); strings.HasPrefix(authHeader, "Bearer ") {
			tokenString = strings.TrimPrefix(authHeader, "Bearer ")
		}
	}
	if tokenString == "" {
		return nil
	}
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return GetJWTSecret(), nil
	})
	if err != nil || !token.Valid {
		return nil
	}
	claims, _ := token.Claims.(*Claims)
	if !RefreshClaims(claims) {
		return nil
	}
	c.Locals("user", claims)
	return claims
}

// isAdminUser — apakah permintaan berasal dari admin yang login
func isAdminUser(c *fiber.Ctx) bool {
	claims := optionalClaims(c)
	return claims != nil && claims.Role == "admin"
}

// staffClaims — data login bila permintaan berasal dari staf redaksi (admin/editor/penulis)
func staffClaims(c *fiber.Ctx) *Claims {
	claims := optionalClaims(c)
	if claims != nil && models.IsStaffRole(claims.Role) {
		return claims
	}
	return nil
}

// newsQueryFilters menerapkan filter umum (status, kategori, tag, pencarian)
// ke query artikel. Dipakai oleh GetNews untuk data & total.
func newsQueryFilters(c *fiber.Ctx, q *gorm.DB) *gorm.DB {
	status := c.Query("status")
	category := c.Query("category")
	if category == "" {
		category = c.Params("category")
	}
	tag := strings.TrimSpace(c.Query("tag"))
	search := strings.TrimSpace(c.Query("q"))

	// Staf melihat draf juga (status=all / status=draft). Penulis hanya melihat beritanya sendiri.
	if staff := staffClaims(c); staff != nil && status != "" {
		if status != "all" {
			q = q.Where("status = ?", status)
		}
		if !canManageAllNews(staff) || c.Query("mine") == "1" {
			q = q.Where("author_id = ?", staff.UserID)
		} else if author := c.QueryInt("author_id", 0); author > 0 {
			q = q.Where("author_id = ?", author)
		}
	} else {
		q = q.Where("is_published = ?", true)
	}

	if category != "" && strings.ToLower(category) != "semua" {
		q = applyCategoryFilter(q, category)
	}
	if tag != "" {
		q = q.Where("CONCAT(',', REPLACE(tags, ', ', ','), ',') LIKE ?", "%,"+tag+",%")
	}
	if search != "" && c.Locals("bm25") != true {
		like := "%" + search + "%"
		q = q.Where("(title LIKE ? OR tags LIKE ? OR excerpt LIKE ?)", like, like, like)
	}
	return q
}

// applyCategoryFilter memfilter berdasarkan slug ATAU nama kategori, termasuk
// seluruh sub-kategori (mis. "pendidikan" ikut memuat "purbalingga").
func applyCategoryFilter(q *gorm.DB, category string) *gorm.DB {
	var root models.Category
	if err := database.DB.Where("slug = ? OR name = ?", category, category).First(&root).Error; err != nil {
		return q.Where("(category = ? OR category_slug = ?)", category, category)
	}

	var all []models.Category
	database.DB.Find(&all)
	ids := []uint{root.ID}
	names := []string{root.Name}
	slugs := []string{root.Slug}
	for i := 0; i < len(ids); i++ {
		for _, cat := range all {
			if cat.ParentID != nil && *cat.ParentID == ids[i] {
				ids = append(ids, cat.ID)
				names = append(names, cat.Name)
				slugs = append(slugs, cat.Slug)
			}
		}
	}
	return q.Where(
		"(category IN ? OR category_slug IN ? OR id IN (SELECT article_id FROM article_categories WHERE category_id IN ?))",
		names, slugs, ids,
	)
}

// GetNews — GET /api/news
// Query: limit, offset (atau page), status, category (slug/nama), tag, q, lite=1 (tanpa konten)
// Total data dikirim lewat header X-Total-Count.
func GetNews(c *fiber.Ctx) error {
	var articles []models.Article
	limit := c.QueryInt("limit", 20)
	if limit <= 0 {
		limit = 20
	} else if limit > 100 {
		limit = 100
	}
	offset := c.QueryInt("offset", 0)
	if page := c.QueryInt("page", 0); page > 1 {
		offset = (page - 1) * limit
	}

	// Pencarian pengunjung (hanya berita terbit): urut relevansi BM25 + koreksi salah ketik.
	// Pencarian staf di dashboard (status=…, termasuk draf) tetap memakai pencocokan teks biasa.
	if search := strings.TrimSpace(c.Query("q")); search != "" && (c.Query("status") == "" || staffClaims(c) == nil) {
		if res, snap, ok := rankedSearch(search); ok {
			return searchNewsRanked(c, res, snap, limit, offset)
		}
	}

	base := newsQueryFilters(c, database.DB.Model(&models.Article{}))

	var total int64
	base.Session(&gorm.Session{}).Count(&total)
	c.Set("X-Total-Count", fmt.Sprintf("%d", total))

	q := base.Session(&gorm.Session{}).Order("created_at desc, id desc").Limit(limit).Offset(offset)
	if c.Query("lite") == "1" {
		q = q.Omit("content")
	}
	if err := q.Find(&articles).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal mengambil berita."})
	}
	attachCategories(articles)
	return c.JSON(articles)
}

// attachCategories mengisi Article.Categories (slug semua kategori) dengan satu query.
func attachCategories(articles []models.Article) {
	if len(articles) == 0 {
		return
	}
	index := make(map[uint]int, len(articles))
	ids := make([]uint, 0, len(articles))
	for i, a := range articles {
		index[a.ID] = i
		ids = append(ids, a.ID)
	}
	var rows []struct {
		ArticleID uint
		Slug      string
	}
	database.DB.Table("article_categories ac").
		Select("ac.article_id, c.slug").
		Joins("JOIN categories c ON c.id = ac.category_id AND c.deleted_at IS NULL").
		Where("ac.article_id IN ?", ids).
		Scan(&rows)
	for _, r := range rows {
		i := index[r.ArticleID]
		articles[i].Categories = append(articles[i].Categories, r.Slug)
	}
}

// ResolveNewsSlug — GET /api/news/resolve/:slug
// Mencari artikel berdasarkan slug aktif atau slug lama (redirect WordPress).
func ResolveNewsSlug(c *fiber.Ctx) error {
	slug := strings.Trim(c.Params("slug"), "/ ")
	var article models.Article
	if err := database.DB.Select("id", "slug").
		Where("slug = ? AND is_published = ?", slug, true).First(&article).Error; err == nil {
		return c.JSON(fiber.Map{"slug": article.Slug})
	}
	var redirect models.ArticleRedirect
	if err := database.DB.Where("old_slug = ?", slug).First(&redirect).Error; err == nil {
		if err := database.DB.Select("id", "slug").
			Where("id = ? AND is_published = ?", redirect.ArticleID, true).First(&article).Error; err == nil {
			return c.JSON(fiber.Map{"slug": article.Slug})
		}
	}
	return c.Status(404).JSON(fiber.Map{"message": "Berita tidak ditemukan."})
}

// TrackNewsView — POST /api/news/:id/view
// Menambah jumlah tayangan (halaman berita di-render statis, jadi dihitung dari browser).
func TrackNewsView(c *fiber.Ctx) error {
	res := database.DB.Model(&models.Article{}).
		Where("id = ? AND is_published = ?", c.Params("id"), true).
		UpdateColumn("view_count", gorm.Expr("view_count + ?", 1))
	if res.RowsAffected == 0 {
		return c.Status(404).JSON(fiber.Map{"success": false})
	}
	// prev = berita yang dibaca sebelumnya dalam kunjungan yang sama (untuk "pembaca juga membaca")
	if id, err := c.ParamsInt("id"); err == nil {
		recordView(uint(id), uint(c.QueryInt("prev", 0)))
	}
	return c.JSON(fiber.Map{"success": true})
}

// GetFeaturedNews — GET /api/news/featured
func GetFeaturedNews(c *fiber.Ctx) error {
	var articles []models.Article
	limit := c.QueryInt("limit", 5)
	database.DB.Omit("content").Where("is_featured = ? AND is_published = ?", true, true).
		Order("created_at desc").Limit(limit).Find(&articles)
	return c.JSON(articles)
}

// GetTrendingNews — GET /api/news/trending
// Artikel bertanda trending; jika belum ada, pakai yang terbanyak dibaca 30 hari terakhir.
func GetTrendingNews(c *fiber.Ctx) error {
	var articles []models.Article
	limit := c.QueryInt("limit", 5)
	if limit <= 0 || limit > 20 {
		limit = 5
	}
	// Berita yang ditandai redaksi "Trending" tampil lebih dulu, sisanya dihitung otomatis
	var pinned []uint
	database.DB.Model(&models.Article{}).Where("is_trending = ? AND is_published = ?", true, true).
		Order("view_count desc").Limit(limit).Pluck("id", &pinned)
	exclude := map[uint]bool{}
	for _, id := range pinned {
		exclude[id] = true
	}
	ids := append(pinned, trendingIDs(limit-len(pinned), exclude)...)
	articles = liteArticlesInOrder(ids)
	if len(articles) == 0 {
		articles = mostViewed(limit, 30)
	}
	return c.JSON(articles)
}

// mostViewed mengambil artikel terbanyak dibaca dalam rentang hari tertentu,
// dengan fallback ke seluruh waktu jika rentang tersebut kosong.
func mostViewed(limit, days int) []models.Article {
	var articles []models.Article
	database.DB.Omit("content").
		Where("is_published = ? AND created_at >= DATE_SUB(NOW(), INTERVAL ? DAY)", true, days).
		Order("view_count desc").Limit(limit).Find(&articles)
	if len(articles) == 0 {
		database.DB.Omit("content").Where("is_published = ?", true).
			Order("view_count desc").Limit(limit).Find(&articles)
	}
	return articles
}

// GetPopularNews — GET /api/news/popular
// Artikel paling banyak dilihat dalam rentang waktu tertentu (days=30 default)
func GetPopularNews(c *fiber.Ctx) error {
	limit := c.QueryInt("limit", 6)
	days := c.QueryInt("days", 30)
	if limit <= 0 {
		limit = 6
	}
	if limit > 20 {
		limit = 20
	}
	if days <= 0 {
		days = 30
	}
	return c.JSON(mostViewed(limit, days))
}

// GetNewsByCategories — GET /api/news/by-categories?cats=pendidikan,artikel&limit=5
// Untuk CategoryBlock: ambil artikel dari beberapa kategori sekaligus (slug atau nama)
func GetNewsByCategories(c *fiber.Ctx) error {
	limit := c.QueryInt("limit", 5)
	if limit <= 0 {
		limit = 5
	}
	if limit > 20 {
		limit = 20
	}

	result := fiber.Map{}
	for _, cat := range strings.Split(c.Query("cats"), ",") {
		cat = strings.TrimSpace(cat)
		if cat == "" {
			continue
		}
		var articles []models.Article
		applyCategoryFilter(database.DB.Omit("content"), cat).
			Where("is_published = ?", true).
			Order("created_at desc").
			Limit(limit).
			Find(&articles)
		result[cat] = articles
	}
	return c.JSON(result)
}

// GetNewsBySlug — GET /api/news/slug/:slug
func GetNewsBySlug(c *fiber.Ctx) error {
	slug := c.Params("slug")
	var article models.Article
	if err := database.DB.Where("slug = ? AND is_published = ?", slug, true).First(&article).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "Berita tidak ditemukan."})
	}
	// track=0: dipakai frontend saat merender halaman; tayangan dihitung dari browser
	if c.Query("track") != "0" {
		database.DB.Model(&article).UpdateColumn("view_count", gorm.Expr("view_count + ?", 1))
		article.ViewCount++
	}
	return c.JSON(articleWithKeyPoints{article, articleKeyPoints(&article)})
}

// GetNewsById — GET /api/news/:id
func GetNewsById(c *fiber.Ctx) error {
	id := c.Params("id")
	var article models.Article
	if err := database.DB.First(&article, id).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "Berita tidak ditemukan."})
	}
	// Draf hanya untuk staf yang berhak mengubahnya
	if !article.IsPublished && !canViewArticle(staffClaims(c), &article) {
		return c.Status(404).JSON(fiber.Map{"message": "Berita tidak ditemukan."})
	}
	return c.JSON(article)
}

// syncArticleCategory menjaga article_categories tetap sejalan dengan kategori utama:
// kategori utama lama dilepas, kategori utama baru ditambahkan, sisanya dibiarkan.
func syncArticleCategory(articleID uint, oldSlug, newSlug string) {
	if articleID == 0 || newSlug == "" || oldSlug == newSlug {
		return
	}
	if oldSlug != "" {
		database.DB.Exec("DELETE ac FROM article_categories ac JOIN categories c ON c.id = ac.category_id WHERE ac.article_id = ? AND c.slug = ?", articleID, oldSlug)
	}
	database.DB.Exec("INSERT IGNORE INTO article_categories (article_id, category_id) SELECT ?, id FROM categories WHERE slug = ? AND deleted_at IS NULL", articleID, newSlug)
}

// categorySlugFor mengembalikan slug kategori berdasarkan nama (untuk artikel dari dashboard).
func categorySlugFor(name string) string {
	if name == "" {
		return ""
	}
	var cat models.Category
	if err := database.DB.Where("name = ? OR slug = ?", name, name).First(&cat).Error; err == nil {
		return cat.Slug
	}
	return generateSlug(name)
}

var htmlTagRegex = regexp.MustCompile("<[^>]*>")

// plainText — teks polos dari HTML: tag dibuang, entitas (&nbsp; &amp;) diterjemahkan.
func plainText(content string) string {
	text := html.UnescapeString(htmlTagRegex.ReplaceAllString(content, " "))
	return strings.Join(strings.Fields(text), " ") // Fields juga memecah spasi non-breaking
}

// estimateReadTime — estimasi menit baca (200 kata per menit, minimal 1).
func estimateReadTime(content string) int {
	return max(1, (len(strings.Fields(plainText(content)))+199)/200)
}

func generateExcerpt(content string, customExcerpt string) string {
	if strings.TrimSpace(customExcerpt) != "" {
		return strings.TrimSpace(customExcerpt)
	}
	plain := plainText(content)
	runes := []rune(plain)
	if len(runes) > 160 {
		return string(runes[:157]) + "..."
	}
	return string(runes)
}

// newsStatus — "published" (terbit), "review" (menunggu persetujuan editor) atau "draft"
func newsStatus(s string) string {
	switch s {
	case "published", "review", "scheduled":
		return s
	}
	return "draft"
}

// parsePublishAt — waktu terbit terjadwal (WIB); harus minimal 1 menit dari sekarang
func parsePublishAt(s string) (*time.Time, string) {
	t, ok := parseOptionalTime(s)
	if !ok || t == nil {
		return nil, "Isi tanggal & jam terbit untuk berita terjadwal."
	}
	if t.Before(time.Now().Add(time.Minute)) {
		return nil, "Jadwal terbit harus di masa depan."
	}
	if t.After(time.Now().AddDate(1, 0, 0)) {
		return nil, "Jadwal terbit paling lama 1 tahun ke depan."
	}
	return t, ""
}

func wibText(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.In(wib).Format("02/01/2006 15:04") + " WIB"
}

// statusFor — kontributor tidak bisa menerbitkan sendiri: permintaan terbit menjadi "review".
func statusFor(claims *Claims, requested string) string {
	status := newsStatus(requested)
	if claims.Role == models.RoleKontributor && (status == "published" || status == "scheduled") {
		return "review"
	}
	return status
}

var newsFieldLabels = map[string]string{
	"title": "judul", "slug": "alamat (slug)", "excerpt": "ringkasan", "content": "isi", "image_url": "foto utama",
	"category": "kategori", "tags": "tag", "author": "nama penulis", "status": "status",
	"is_featured": "berita unggulan", "is_trending": "trending", "publish_at": "jadwal terbit",
	"alt_title": "judul alternatif (uji A/B)",
}

// cleanAltTitle — judul alternatif yang sama dengan judul utama tidak ada gunanya diuji.
func cleanAltTitle(alt, main string) string {
	alt = strings.TrimSpace(alt)
	if strings.EqualFold(alt, strings.TrimSpace(main)) {
		return ""
	}
	return truncate(alt, 255)
}

// CreateNews — POST /api/news (staf redaksi)
func CreateNews(c *fiber.Ctx) error {
	type Input struct {
		Title       string `json:"title"`
		AltTitle    string `json:"altTitle"`
		Slug        string `json:"slug"`
		Excerpt     string `json:"excerpt"`
		Content     string `json:"content"`
		ImageURL    string `json:"imageUrl"`
		Category    string `json:"category"`
		Tags        string `json:"tags"`
		Author      string `json:"author"`
		Status      string `json:"status"`
		IsFeatured  bool   `json:"isFeatured"`
		IsTrending  bool   `json:"isTrending"`
		IsPublished bool   `json:"isPublished"`
		PublishAt   string `json:"publishAt"`
	}
	var input Input
	if err := c.BodyParser(&input); err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Format tidak valid."})
	}
	input.Content = sanitizeContent(input.Content)
	if strings.TrimSpace(input.Title) == "" {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Judul wajib diisi."})
	}
	if strings.TrimSpace(input.Content) == "" {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Konten wajib diisi."})
	}
	claims := currentClaims(c)
	// Penulis: nama di berita selalu nama akunnya, dan tidak bisa menandai unggulan/trending
	if claims.Role == models.RolePenulis || claims.Role == models.RoleKontributor {
		input.Author = claims.Name
		input.IsFeatured, input.IsTrending = false, false
	}
	if strings.TrimSpace(input.Author) == "" {
		input.Author = claims.Name
	}

	// Auto-generate slug if empty
	if input.Slug == "" {
		input.Slug = generateSlug(input.Title)
	}

	// Ensure unique slug (using Unscoped to prevent collision with soft-deleted rows)
	slug := input.Slug
	counter := 1
	for {
		var existing models.Article
		if database.DB.Unscoped().Where("slug = ?", slug).First(&existing).Error != nil {
			break
		}
		slug = input.Slug + "-" + fmt.Sprintf("%d", counter)
		counter++
	}

	status := statusFor(claims, input.Status)
	var publishAt *time.Time
	if status == "scheduled" {
		var msg string
		if publishAt, msg = parsePublishAt(input.PublishAt); msg != "" {
			return c.Status(400).JSON(fiber.Map{"success": false, "error": msg})
		}
	}
	article := models.Article{
		PublishAt:     publishAt,
		Title:         input.Title,
		AltTitle:      cleanAltTitle(input.AltTitle, input.Title),
		Slug:          slug,
		Excerpt:       generateExcerpt(input.Content, input.Excerpt),
		Content:       input.Content,
		ImageURL:      input.ImageURL,
		Category:      input.Category,
		CategorySlug:  categorySlugFor(input.Category),
		ReadTime:      estimateReadTime(input.Content),
		Tags:          input.Tags,
		Author:        strings.TrimSpace(input.Author),
		Status:        status,
		IsFeatured:    input.IsFeatured,
		IsTrending:    input.IsTrending,
		IsPublished:   status == "published",
		AuthorID:      claims.UserID,
		CreatedByName: claims.Name,
		UpdatedByID:   claims.UserID,
		UpdatedByName: claims.Name,
	}

	if err := database.DB.Create(&article).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "Gagal menyimpan berita."})
	}
	syncArticleCategory(article.ID, "", article.CategorySlug)
	saveRevision(&article, claims.UserID, claims.Name, "Versi pertama")
	detail := "Disimpan sebagai draf"
	switch status {
	case "published":
		detail = "Langsung diterbitkan"
	case "review":
		detail = "Dikirim ke editor untuk disetujui"
	case "scheduled":
		detail = "Dijadwalkan terbit " + wibText(publishAt)
	}
	logActivity(c, "buat", "berita", article.ID, article.Title, detail)
	return c.Status(201).JSON(fiber.Map{"success": true, "data": article})
}

// UpdateNews — PUT /api/news/:id (staf; penulis hanya beritanya sendiri)
func UpdateNews(c *fiber.Ctx) error {
	id := c.Params("id")
	var article models.Article
	if err := database.DB.First(&article, id).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"success": false, "error": "Berita tidak ditemukan."})
	}
	claims := currentClaims(c)
	if !canEditArticle(claims, &article) {
		return c.Status(403).JSON(fiber.Map{"success": false, "error": editDeniedMessage(claims, &article, "mengubah")})
	}

	type Input struct {
		Title      string  `json:"title"`
		AltTitle   *string `json:"altTitle"` // nil = tidak diubah, "" = hentikan uji judul
		Slug       string  `json:"slug"`
		Excerpt    string `json:"excerpt"`
		Content    string `json:"content"`
		ImageURL   string `json:"imageUrl"`
		Category   string `json:"category"`
		Tags       string `json:"tags"`
		Author     string `json:"author"`
		Status     string `json:"status"`
		IsFeatured *bool  `json:"isFeatured"`
		IsTrending *bool  `json:"isTrending"`
		PublishAt  string `json:"publishAt"`
	}
	var input Input
	if err := c.BodyParser(&input); err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Format tidak valid."})
	}
	input.Content = sanitizeContent(input.Content)
	if claims.Role == models.RolePenulis || claims.Role == models.RoleKontributor {
		input.Author = ""
		input.IsFeatured, input.IsTrending = nil, nil
	}

	oldCategorySlug, oldArticleSlug := article.CategorySlug, article.Slug
	updates := make(map[string]interface{})
	if strings.TrimSpace(input.Title) != "" {
		updates["title"] = input.Title
	}
	if input.AltTitle != nil {
		main := article.Title
		if t, ok := updates["title"].(string); ok {
			main = t
		}
		updates["alt_title"] = cleanAltTitle(*input.AltTitle, main)
	}
	if strings.TrimSpace(input.Content) != "" {
		updates["content"] = input.Content
		updates["read_time"] = estimateReadTime(input.Content)
		updates["excerpt"] = generateExcerpt(input.Content, input.Excerpt)
	} else if strings.TrimSpace(input.Excerpt) != "" {
		updates["excerpt"] = input.Excerpt
	}
	if input.ImageURL != "" {
		updates["image_url"] = input.ImageURL
	}
	if input.Category != "" {
		updates["category"] = input.Category
		updates["category_slug"] = categorySlugFor(input.Category)
	}
	if input.Tags != "" {
		updates["tags"] = input.Tags
	}
	if strings.TrimSpace(input.Author) != "" {
		updates["author"] = strings.TrimSpace(input.Author)
	}
	if input.Status != "" {
		status := statusFor(claims, input.Status)
		updates["status"] = status
		updates["is_published"] = status == "published"
		// Dikirim ulang / diterbitkan: catatan penolakan sebelumnya tidak berlaku lagi
		if status != "draft" {
			updates["review_note"] = ""
		}
		if status == "scheduled" {
			t, msg := parsePublishAt(input.PublishAt)
			if msg != "" {
				return c.Status(400).JSON(fiber.Map{"success": false, "error": msg})
			}
			if article.PublishAt == nil || !article.PublishAt.Equal(*t) {
				updates["publish_at"] = t
			}
		} else if article.PublishAt != nil {
			// NULL eksplisit: nilai nil biasa akan dianggap "tidak berubah" saat dibandingkan di bawah
			updates["publish_at"] = gorm.Expr("NULL")
		}
	}
	if input.IsFeatured != nil {
		updates["is_featured"] = *input.IsFeatured
	}
	if input.IsTrending != nil {
		updates["is_trending"] = *input.IsTrending
	}

	// Validate slug uniqueness if updated
	if input.Slug != "" && input.Slug != article.Slug {
		var existing models.Article
		if database.DB.Unscoped().Where("slug = ? AND id != ?", input.Slug, article.ID).First(&existing).Error == nil {
			return c.Status(400).JSON(fiber.Map{"success": false, "error": "Slug sudah digunakan oleh artikel lain."})
		}
		updates["slug"] = input.Slug
	}

	// Hanya kolom yang benar-benar berubah yang disimpan & dicatat
	current := map[string]interface{}{
		"title": article.Title, "slug": article.Slug, "excerpt": article.Excerpt, "content": article.Content,
		"read_time": article.ReadTime, "image_url": article.ImageURL, "category": article.Category,
		"category_slug": article.CategorySlug, "tags": article.Tags, "author": article.Author, "status": article.Status,
		"is_published": article.IsPublished, "is_featured": article.IsFeatured, "is_trending": article.IsTrending,
		"review_note": article.ReviewNote, "alt_title": article.AltTitle,
	}
	var changed []string
	for key, value := range updates {
		if current[key] == value {
			delete(updates, key)
		} else if label, ok := newsFieldLabels[key]; ok {
			changed = append(changed, label)
		}
	}
	if len(updates) == 0 {
		return c.JSON(fiber.Map{"success": true, "data": article})
	}
	sort.Strings(changed)
	updates["updated_by_id"] = claims.UserID
	updates["updated_by_name"] = claims.Name
	contentChanged := false
	for key := range updates {
		if revisionFields[key] {
			contentChanged = true
		}
	}
	if contentChanged {
		ensureBaseRevision(&article)
	}

	if err := database.DB.Model(&models.Article{}).Where("id = ?", article.ID).Updates(updates).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "Gagal memperbarui berita."})
	}
	if newSlug, ok := updates["category_slug"].(string); ok {
		syncArticleCategory(article.ID, oldCategorySlug, newSlug)
	}
	// uji judul: hasil lama tidak berlaku begitu salah satu judul diganti
	_, titleChanged := updates["title"]
	_, altChanged := updates["alt_title"]
	if titleChanged || altChanged {
		resetHeadline(database.DB, article.ID)
	} else if _, ok := updates["is_published"]; ok {
		invalidateHeadlines()
	}
	// Link lama tetap hidup bila slug diganti
	if newSlug, ok := updates["slug"].(string); ok {
		database.DB.Exec("DELETE FROM article_redirects WHERE old_slug = ?", newSlug)
		database.DB.Exec("INSERT INTO article_redirects (old_slug, article_id) VALUES (?, ?) ON DUPLICATE KEY UPDATE article_id = VALUES(article_id)", oldArticleSlug, article.ID)
	}

	action := "ubah"
	if status, ok := updates["status"].(string); ok {
		switch {
		case status == "published" && article.Status == "review":
			action = "setujui"
		case status == "published":
			action = "terbitkan"
		case status == "review":
			action = "kirim"
		case status == "scheduled":
			action = "jadwalkan"
		case article.Status == "published":
			action = "tarik"
		}
	} else if _, ok := updates["publish_at"]; ok {
		action = "jadwalkan"
	}
	article = reloadArticle(article.ID)
	detail := "Mengubah: " + strings.Join(changed, ", ")
	if action == "jadwalkan" {
		detail = "Terbit otomatis " + wibText(article.PublishAt)
	}
	if contentChanged {
		saveRevision(&article, claims.UserID, claims.Name, detail)
	}
	logActivity(c, action, "berita", article.ID, article.Title, detail)
	return c.JSON(fiber.Map{"success": true, "data": article})
}

// DeleteNews — DELETE /api/news/:id (staf; penulis hanya beritanya sendiri)
func DeleteNews(c *fiber.Ctx) error {
	id := c.Params("id")
	var article models.Article
	if err := database.DB.First(&article, id).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"success": false, "error": "Berita tidak ditemukan."})
	}
	if claims := currentClaims(c); !canEditArticle(claims, &article) {
		return c.Status(403).JSON(fiber.Map{"success": false, "error": editDeniedMessage(claims, &article, "menghapus")})
	}
	if err := database.DB.Delete(&article).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "Gagal menghapus berita."})
	}
	detail := "Penulis: " + article.Author
	if article.IsPublished {
		detail += " · sebelumnya sudah terbit"
	}
	logActivity(c, "hapus", "berita", article.ID, article.Title, detail)
	return c.JSON(fiber.Map{"success": true})
}

// ReviewNews — POST /api/news/:id/review (admin & editor)
// Body: {"keputusan": "setujui" | "tolak", "catatan": "..."} untuk tulisan kontributor yang menunggu persetujuan.
func ReviewNews(c *fiber.Ctx) error {
	var article models.Article
	if err := database.DB.First(&article, c.Params("id")).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"success": false, "error": "Berita tidak ditemukan."})
	}
	if article.Status != "review" {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Berita ini tidak sedang menunggu persetujuan."})
	}
	var input struct {
		Keputusan  string `json:"keputusan"`
		Catatan    string `json:"catatan"`
		TerbitPada string `json:"terbit_pada"`
	}
	if err := c.BodyParser(&input); err != nil {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Format tidak valid."})
	}
	note := strings.TrimSpace(input.Catatan)
	if len([]rune(note)) > 2000 {
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Catatan maksimal 2000 karakter."})
	}
	claims := currentClaims(c)
	updates := map[string]interface{}{"updated_by_id": claims.UserID, "updated_by_name": claims.Name}
	var action, detail string
	switch input.Keputusan {
	case "setujui":
		updates["status"], updates["is_published"], updates["review_note"] = "published", true, ""
		action, detail = "setujui", "Disetujui dan diterbitkan"
		if strings.TrimSpace(input.TerbitPada) != "" {
			t, msg := parsePublishAt(input.TerbitPada)
			if msg != "" {
				return c.Status(400).JSON(fiber.Map{"success": false, "error": msg})
			}
			updates["status"], updates["is_published"], updates["publish_at"] = "scheduled", false, t
			detail = "Disetujui, terbit otomatis " + wibText(t)
		}
		if note != "" {
			detail += ": " + note
		}
	case "tolak":
		if len([]rune(note)) < 3 {
			return c.Status(400).JSON(fiber.Map{"success": false, "error": "Tuliskan alasan/catatan perbaikan untuk kontributor."})
		}
		updates["status"], updates["is_published"], updates["review_note"] = "draft", false, note
		action, detail = "tolak", note
	default:
		return c.Status(400).JSON(fiber.Map{"success": false, "error": "Keputusan harus setujui atau tolak."})
	}
	if err := database.DB.Model(&models.Article{}).Where("id = ?", article.ID).Updates(updates).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"success": false, "error": "Gagal menyimpan keputusan."})
	}
	article = reloadArticle(article.ID)
	logActivity(c, action, "berita", article.ID, article.Title, detail)
	return c.JSON(fiber.Map{"success": true, "data": article})
}

// GetSitemapNews — GET /api/news/sitemap?page=1&limit=5000[&hours=48]
// Data ringkas berita terbit untuk sitemap.xml & Google News (tanpa isi).
func GetSitemapNews(c *fiber.Ctx) error {
	limit := c.QueryInt("limit", 5000)
	if limit <= 0 || limit > 5000 {
		limit = 5000
	}
	page := c.QueryInt("page", 1)
	if page < 1 {
		page = 1
	}
	q := database.DB.Model(&models.Article{}).Where("is_published = ?", true)
	if hours := c.QueryInt("hours", 0); hours > 0 && hours <= 24*7 {
		q = q.Where("created_at >= ?", time.Now().Add(-time.Duration(hours)*time.Hour))
	}
	var total int64
	q.Session(&gorm.Session{}).Count(&total)
	c.Set("X-Total-Count", fmt.Sprintf("%d", total))
	type item struct {
		Slug      string    `json:"slug"`
		Title     string    `json:"title"`
		CreatedAt time.Time `json:"createdAt"`
		UpdatedAt time.Time `json:"updatedAt"`
	}
	rows := make([]item, 0)
	q.Session(&gorm.Session{}).Select("slug", "title", "created_at", "updated_at").Order("created_at desc, id desc").Limit(limit).Offset((page - 1) * limit).Scan(&rows)
	return c.JSON(rows)
}

func generateSlug(title string) string {
	slug := strings.ToLower(title)
	slug = strings.ReplaceAll(slug, " ", "-")
	var result strings.Builder
	for _, r := range slug {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			result.WriteRune(r)
		}
	}
	s := result.String()
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	return strings.Trim(s, "-")
}