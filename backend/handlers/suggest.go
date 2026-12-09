package handlers

import (
	"strings"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
)

// ---------- Saran pencarian saat mengetik ----------

const suggestMaxQuery = 80

// SearchSuggest — GET /api/search/suggest?q=  (publik)
// queries: kalimat pencarian yang dilengkapi dari kosakata judul/tag, hanya yang menemukan berita
// (lihat nlp/suggest.go). articles: paling banyak 4 berita teratas BM25 untuk ketikan saat ini.
// corrected: ejaan yang dipakai bila ketikan salah ("pendidkan" → "pendidikan") untuk "Maksud Anda".
func SearchSuggest(c *fiber.Ctx) error {
	raw := c.Query("q")
	if utf8.RuneCountInString(raw) > suggestMaxQuery {
		raw = string([]rune(raw)[:suggestMaxQuery])
	}
	out := fiber.Map{"queries": []any{}, "articles": []fiber.Map{}, "corrected": ""}
	q := strings.TrimSpace(raw)
	if utf8.RuneCountInString(q) < 2 {
		return c.JSON(out)
	}
	aiMu.RLock()
	idx := searchIdx
	aiMu.RUnlock()
	if idx == nil {
		return c.JSON(out)
	}
	queries := idx.Suggest(raw, 5)
	out["queries"] = queries

	res := idx.Search(q, 8) // lebihkan sedikit: berita yang baru ditarik dari terbit disaring di bawah
	out["corrected"] = res.Corrected
	if len(res.IDs) == 0 && len(queries) > 0 {
		// kata terakhir masih terlalu pendek untuk dicari ("banjir ba") → berita untuk saran teratas
		res = idx.Search(queries[0].Text, 8)
	}
	arts := liteArticlesInOrder(res.IDs)
	list := []fiber.Map{}
	for _, a := range arts {
		list = append(list, fiber.Map{"id": a.ID, "slug": a.Slug, "title": a.Title, "imageUrl": a.ImageURL, "category": a.Category, "createdAt": a.CreatedAt})
		if len(list) == 4 {
			break
		}
	}
	out["articles"] = list
	c.Set("Cache-Control", "public, max-age=60")
	return c.JSON(out)
}
