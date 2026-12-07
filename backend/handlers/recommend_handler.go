package handlers

import (
	"math"
	"sort"
	"time"

	"news-portal-backend/database"
	"news-portal-backend/models"

	"github.com/gofiber/fiber/v2"
)

type candidate struct {
	id    uint
	sim   float64 // kemiripan isi 0..1
	cov   float64 // "pembaca juga membaca" ternormalisasi 0..1
	score float64
}

func ageDays(t time.Time) float64 {
	d := time.Since(t).Hours() / 24
	if d < 0 {
		return 0
	}
	return d
}

func popularity(idx *recIndex, views int) float64 {
	if idx.maxViews <= 0 {
		return 0
	}
	return math.Log1p(float64(views)) / math.Log1p(float64(idx.maxViews))
}

// pickDiverse memilih n kandidat terbaik sambil menghindari yang isinya hampir sama satu sama lain
// (Maximal Marginal Relevance, λ = 0,75).
func pickDiverse(idx *recIndex, cands []candidate, n int) []uint {
	const lambda = 0.75
	sort.Slice(cands, func(i, j int) bool { return cands[i].score > cands[j].score })
	if len(cands) > 40 {
		cands = cands[:40]
	}
	picked := make([]uint, 0, n)
	used := make([]bool, len(cands))
	for len(picked) < n {
		best, bestVal := -1, math.Inf(-1)
		for _, allowTwins := range []bool{false, true} {
			for i, c := range cands {
				if used[i] {
					continue
				}
				var maxSim float64
				for _, p := range picked {
					if s := idx.sim(c.id, p); s > maxSim {
						maxSim = s
					}
				}
				// berita yang hampir kembar dengan yang sudah terpilih hanya dipakai bila tak ada pilihan lain
				if maxSim > 0.85 && !allowTwins {
					continue
				}
				if v := lambda*c.score - (1-lambda)*maxSim; v > bestVal {
					best, bestVal = i, v
				}
			}
			if best >= 0 {
				break
			}
		}
		if best < 0 {
			break
		}
		used[best] = true
		picked = append(picked, cands[best].id)
	}
	return picked
}

// liteArticlesInOrder memuat berita terbit (tanpa isi) sesuai urutan ID
func liteArticlesInOrder(ids []uint) []models.Article {
	out := make([]models.Article, 0, len(ids))
	if len(ids) == 0 {
		return out
	}
	var rows []models.Article
	database.DB.Omit("content").Where("id IN ? AND is_published = ?", ids, true).Find(&rows)
	byID := make(map[uint]models.Article, len(rows))
	for _, a := range rows {
		byID[a.ID] = a
	}
	for _, id := range ids {
		if a, ok := byID[id]; ok {
			out = append(out, a)
		}
	}
	attachCategories(out)
	return out
}

// GetRelatedNews — GET /api/news/:id/related?limit=8
// Gabungan: kemiripan isi (TF-IDF) + "pembaca juga membaca", disesuaikan dengan kebaruan
// & popularitas, lalu dipilih beragam. Kekurangan diisi berita terbaru sekategori.
func GetRelatedNews(c *fiber.Ctx) error {
	limit := c.QueryInt("limit", 8)
	if limit <= 0 || limit > 20 {
		limit = 8
	}
	var self models.Article
	if err := database.DB.Select("id", "category_slug").Where("id = ? AND is_published = ?", c.Params("id"), true).First(&self).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "Berita tidak ditemukan."})
	}

	cands := map[uint]*candidate{}
	get := func(id uint) *candidate {
		if cands[id] == nil {
			cands[id] = &candidate{id: id}
		}
		return cands[id]
	}
	idx := currentIndex()
	// Sumber rekomendasi (untuk pemeriksaan): "isi" = dari indeks kemiripan, "cadangan" = berita ini
	// belum masuk indeks (baru terbit, indeks diperbarui ±10 detik) sehingga memakai berita sekategori
	c.Set("X-Recommend-Source", "cadangan")
	if idx != nil {
		if v := idx.vecs[self.ID]; v != nil {
			c.Set("X-Recommend-Source", "isi")
			for doc, s := range idx.scoreVec(v) {
				if doc != self.ID && s >= 0.05 {
					get(doc).sim = s
				}
			}
		}
	}
	// "pembaca juga membaca": minimal 2 kali dibaca berurutan agar tidak sekadar kebetulan
	var co []models.ArticleCovisit
	database.DB.Where("(a_id = ? OR b_id = ?) AND count >= 2", self.ID, self.ID).Order("count desc").Limit(50).Find(&co)
	var maxCo int64
	for _, x := range co {
		if x.Count > maxCo {
			maxCo = x.Count
		}
	}
	for _, x := range co {
		other := x.AID
		if other == self.ID {
			other = x.BID
		}
		get(other).cov = float64(x.Count) / float64(maxCo)
	}

	picked := []uint{}
	if idx != nil {
		list := make([]candidate, 0, len(cands))
		for _, cd := range cands {
			d, ok := idx.docs[cd.id]
			if !ok {
				continue
			}
			base := cd.sim
			if cd.cov > 0 {
				base = 0.65*cd.sim + 0.35*cd.cov
			}
			// berita lama tetap boleh muncul bila sangat relevan, tetapi nilainya turun perlahan
			fresh := 0.6 + 0.4*math.Exp(-ageDays(d.Created)/365)
			cd.score = base*fresh + 0.05*popularity(idx, d.Views)
			list = append(list, *cd)
		}
		picked = pickDiverse(idx, list, limit)
	}

	// Kekurangan (mis. berita tanpa kata khas): berita terbaru sekategori, lalu terbaru
	if len(picked) < limit {
		exclude := append([]uint{self.ID}, picked...)
		var fill []uint
		if self.CategorySlug != "" {
			database.DB.Model(&models.Article{}).Where("is_published = ? AND id NOT IN ? AND category_slug = ?", true, exclude, self.CategorySlug).
				Order("created_at desc").Limit(limit-len(picked)).Pluck("id", &fill)
		}
		picked = append(picked, fill...)
		if len(picked) < limit {
			fill = nil
			database.DB.Model(&models.Article{}).Where("is_published = ? AND id NOT IN ?", true, append([]uint{self.ID}, picked...)).
				Order("created_at desc").Limit(limit-len(picked)).Pluck("id", &fill)
			picked = append(picked, fill...)
		}
	}
	return c.JSON(liteArticlesInOrder(picked))
}

// trendingIDs — berita yang sedang ramai: tayangan 3 hari terakhir (hari ini paling berbobot)
// dibagi umur berita, sehingga berita lama yang dulu viral turun dengan sendirinya.
func trendingIDs(limit int, exclude map[uint]bool) []uint {
	if limit <= 0 {
		return nil
	}
	now := time.Now().In(wib)
	weight := map[string]float64{
		now.Format("2006-01-02"):                  1,
		now.AddDate(0, 0, -1).Format("2006-01-02"): 0.6,
		now.AddDate(0, 0, -2).Format("2006-01-02"): 0.35,
	}
	days := make([]string, 0, 3)
	for d := range weight {
		days = append(days, d)
	}
	var rows []models.ArticleDailyView
	database.DB.Where("day IN ?", days).Find(&rows)
	hot := map[uint]float64{}
	for _, r := range rows {
		if !exclude[r.ArticleID] {
			hot[r.ArticleID] += float64(r.Views) * weight[r.Day]
		}
	}
	ids := []uint{}
	if len(hot) > 0 {
		keys := make([]uint, 0, len(hot))
		for id := range hot {
			keys = append(keys, id)
		}
		var arts []models.Article
		database.DB.Select("id", "created_at").Where("id IN ? AND is_published = ?", keys, true).Find(&arts)
		type sc struct {
			id uint
			v  float64
		}
		list := make([]sc, 0, len(arts))
		for _, a := range arts {
			list = append(list, sc{a.ID, hot[a.ID] / math.Pow(ageDays(a.CreatedAt)+2, 0.5)})
		}
		sort.Slice(list, func(i, j int) bool { return list[i].v > list[j].v })
		for _, x := range list {
			if len(ids) >= limit {
				break
			}
			ids = append(ids, x.id)
			exclude[x.id] = true
		}
	}
	if len(ids) < limit {
		// Belum ada data harian (mis. baru dipasang): rumus gaya Hacker News dari total tayangan 30 hari
		skip := []uint{0}
		for id := range exclude {
			skip = append(skip, id)
		}
		var fill []uint
		database.DB.Model(&models.Article{}).
			Where("is_published = ? AND created_at >= ? AND id NOT IN ?", true, time.Now().AddDate(0, 0, -30), skip).
			Order("view_count / POW(TIMESTAMPDIFF(HOUR, created_at, NOW()) + 2, 1.5) DESC").
			Limit(limit-len(ids)).Pluck("id", &fill)
		ids = append(ids, fill...)
	}
	return ids
}

// GetForYou — GET /api/user/recommendations?limit=6 (perlu login)
// Minat pembaca dirangkum dari riwayat bacanya (bacaan baru lebih berbobot), lalu dicari berita
// 90 hari terakhir yang paling cocok dan belum dibaca.
func GetForYou(c *fiber.Ctx) error {
	limit := c.QueryInt("limit", 6)
	if limit <= 0 || limit > 12 {
		limit = 6
	}
	claims := currentClaims(c)
	empty := make([]models.Article, 0)
	idx := currentIndex()
	if idx == nil {
		return c.JSON(empty)
	}
	var hist []models.ReadingHistory
	database.DB.Where("user_id = ?", claims.UserID).Order("read_at desc").Limit(50).Find(&hist)
	if len(hist) < 2 {
		return c.JSON(empty)
	}
	interest := map[int]float64{}
	read := map[uint]bool{}
	for _, h := range hist {
		read[h.NewsID] = true
		w := math.Exp(-ageDays(h.ReadAt) / 30)
		for t, x := range idx.vecs[h.NewsID] {
			interest[t] += x * w
		}
	}
	var norm float64
	for _, x := range interest {
		norm += x * x
	}
	if norm == 0 {
		return c.JSON(empty)
	}
	norm = math.Sqrt(norm)
	for t := range interest {
		interest[t] /= norm
	}
	list := []candidate{}
	for doc, s := range idx.scoreVec(interest) {
		d, ok := idx.docs[doc]
		if read[doc] || !ok || s < 0.05 {
			continue
		}
		age := ageDays(d.Created)
		if age > 90 {
			continue
		}
		list = append(list, candidate{id: doc, sim: s, score: s*(0.5+0.5*math.Exp(-age/14)) + 0.03*popularity(idx, d.Views)})
	}
	return c.JSON(liteArticlesInOrder(pickDiverse(idx, list, limit)))
}

// recordView — tayangan harian (Trending) & urutan baca (pembaca juga membaca)
func recordView(id, prev uint) {
	database.DB.Exec("INSERT INTO article_daily_views (article_id, day, views) VALUES (?, ?, 1) ON DUPLICATE KEY UPDATE views = views + 1", id, todayWIB())
	if prev == 0 || prev == id {
		return
	}
	var n int64
	database.DB.Model(&models.Article{}).Where("id = ? AND is_published = ?", prev, true).Count(&n)
	if n == 0 {
		return
	}
	a, b := prev, id
	if a > b {
		a, b = b, a
	}
	database.DB.Exec("INSERT INTO article_covisits (a_id, b_id, count) VALUES (?, ?, 1) ON DUPLICATE KEY UPDATE count = count + 1", a, b)
}
