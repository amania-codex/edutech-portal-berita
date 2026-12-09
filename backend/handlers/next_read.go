package handlers

import (
	"math"

	"news-portal-backend/database"
	"news-portal-backend/models"

	"github.com/gofiber/fiber/v2"
)

// ---------- "Baca selanjutnya" di akhir berita ----------
//
// Satu berita besar yang paling mungkin dibaca setelah berita ini, dengan alasannya. Server
// mengirim beberapa calon berurutan; browser melewati yang sudah ada di riwayat baca pembaca.
//  1. kelanjutan peristiwa: berita yang terbit SESUDAH berita ini dalam kelompok peristiwa yang sama
//  2. gabungan "banyak dibaca setelah berita ini" (kunjungan berurutan) & kemiripan isi,
//     disesuaikan kebaruan & kualitas baca; berita yang hampir kembar (> 0,85) dilewati
//  3. kekurangan diisi berita yang sedang ramai dibaca

const (
	nextMaxStory = 2
	nextTwinSim  = 0.85
)

const (
	reasonStory    = "Kelanjutan peristiwa ini"
	reasonCovisit  = "Banyak dibaca setelah berita ini"
	reasonSimilar  = "Topik serupa"
	reasonTrending = "Sedang ramai dibaca"
)

// GetNextRead — GET /api/news/:id/next?limit=6
func GetNextRead(c *fiber.Ctx) error {
	limit := c.QueryInt("limit", 6)
	if limit <= 0 || limit > 10 {
		limit = 6
	}
	var self models.Article
	if err := database.DB.Select("id").Where("id = ? AND is_published = ?", c.Params("id"), true).First(&self).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "Berita tidak ditemukan."})
	}
	reason := map[uint]string{}
	order := []uint{}
	used := map[uint]bool{self.ID: true}
	add := func(id uint, why string) {
		if !used[id] && len(order) < limit {
			used[id] = true
			order = append(order, id)
			reason[id] = why
		}
	}

	if idx := currentIndex(); idx != nil {
		if st := idx.storyOf(self.ID); st != nil {
			after, n := false, 0
			for _, m := range st.Members {
				if m == self.ID {
					after = true
					continue
				}
				if after && n < nextMaxStory {
					add(m, reasonStory)
					n++
				}
			}
		}

		cands := map[uint]*candidate{}
		get := func(id uint) *candidate {
			if cands[id] == nil {
				cands[id] = &candidate{id: id}
			}
			return cands[id]
		}
		var twins map[uint]bool
		if v := idx.vecs[self.ID]; v != nil {
			twins = map[uint]bool{}
			for doc, s := range idx.scoreVec(v) {
				if doc == self.ID || s < 0.05 {
					continue
				}
				if s > nextTwinSim {
					twins[doc] = true
					continue
				}
				get(doc).sim = s
			}
		}
		var co []models.ArticleCovisit
		database.DB.Where("(a_id = ? OR b_id = ?) AND count >= 2", self.ID, self.ID).Order("count desc").Limit(50).Find(&co)
		var maxCo int64
		for _, x := range co {
			maxCo = max(maxCo, x.Count)
		}
		for _, x := range co {
			other := x.AID
			if other == self.ID {
				other = x.BID
			}
			if !twins[other] {
				get(other).cov = float64(x.Count) / float64(maxCo)
			}
		}
		why := map[uint]string{}
		list := make([]candidate, 0, len(cands))
		for _, cd := range cands {
			d, ok := idx.docs[cd.id]
			if !ok || used[cd.id] {
				continue
			}
			fresh := 0.5 + 0.5*math.Exp(-ageDays(d.Created)/180)
			simPart, covPart := 0.6*cd.sim*fresh, 0.4*cd.cov
			cd.score = (simPart + covPart) * (1 + 0.5*(idx.qualityOf(cd.id)-1))
			why[cd.id] = reasonSimilar
			if covPart > simPart {
				why[cd.id] = reasonCovisit
			}
			list = append(list, *cd)
		}
		for _, id := range pickDiverse(idx, capPerStory(idx, list), limit) {
			add(id, why[id])
		}
	}
	if len(order) < limit {
		for _, id := range trendingIDs(limit-len(order), used) {
			// trendingIDs menandai exclude sendiri; tambahkan langsung
			if len(order) < limit {
				order = append(order, id)
				reason[id] = reasonTrending
			}
		}
	}

	items := []fiber.Map{}
	for _, a := range liteArticlesInOrder(order) {
		items = append(items, fiber.Map{
			"id": a.ID, "slug": a.Slug, "title": a.Title, "excerpt": a.Excerpt, "imageUrl": a.ImageURL,
			"category": a.Category, "createdAt": a.CreatedAt, "readTime": a.ReadTime, "reason": reason[a.ID],
		})
	}
	return c.JSON(items)
}
