package handlers

// Algoritma cerdas portal (perhitungannya di paket nlp):
//
//	Pencarian          : BM25 + stemming Bahasa Indonesia (Tala) + koreksi salah ketik (Levenshtein)
//	Sentimen komentar  : Multinomial Naive Bayes, dilatih dari data awal + koreksi admin
//	Saran kategori     : Multinomial Naive Bayes, dilatih dari berita terbit
//	Saran tag          : k-Nearest Neighbors di atas vektor TF-IDF (tag berita yang paling mirip)
//	Cek berita ganda   : cosine similarity TF-IDF
//	Ringkasan otomatis : TextRank
//	Urutan poster      : Thompson Sampling (multi-armed bandit)

import (
	"log"
	"math"
	"math/rand"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"news-portal-backend/database"
	"news-portal-backend/models"
	"news-portal-backend/nlp"

	"github.com/gofiber/fiber/v2"
)

var (
	aiMu sync.RWMutex

	searchIdx   *nlp.SearchIndex
	catModel    *nlp.NaiveBayes
	catEval     *nlp.Evaluation
	catTrainN   int
	catTestN    int
	textBuiltAt time.Time
	textBuildMs int64
	// waktu data indeks dibaca: berita yang berubah sesudahnya belum ada di indeks
	searchSnapshot time.Time

	sentModel   *nlp.NaiveBayes
	sentEval    *nlp.Evaluation
	sentLexEval *nlp.Evaluation
	sentSeedN   int
	sentAdminN  int
)

// categoryFeatures — judul (dua kali, karena paling mewakili), tag, dan 300 kata awal isi.
func categoryFeatures(title, tags, body string) []string {
	words := strings.Fields(body)
	if len(words) > 300 {
		words = words[:300]
	}
	return nlp.Terms(title + " " + title + " " + tags + " " + strings.Join(words, " "))
}

// buildTextModels membangun indeks pencarian & model kategori dari berita terbit (dipanggil rebuildRecommender).
func buildTextModels(rows []models.Article, snapshot time.Time) {
	start := time.Now()
	docs := make([]nlp.SearchDoc, len(rows))
	var all, train, test []nlp.Example
	for i, a := range rows {
		text := nlp.PlainText(a.Content)
		docs[i] = nlp.SearchDoc{ID: a.ID, Title: a.Title, Tags: a.Tags, Text: text}
		if strings.TrimSpace(a.Category) == "" {
			continue
		}
		ex := nlp.Example{Features: categoryFeatures(a.Title, a.Tags, text), Label: a.Category}
		all = append(all, ex)
		// 20% berita (ID kelipatan 5) dipisah sebagai data uji untuk mengukur akurasi
		if a.ID%5 == 0 {
			test = append(test, ex)
		} else {
			train = append(train, ex)
		}
	}
	idx := nlp.BuildSearchIndex(docs)
	model := nlp.TrainNaiveBayes(all) // model yang dipakai: dilatih dengan semua berita
	var ev *nlp.Evaluation
	if len(train) > 0 && len(test) > 0 {
		ev = nlp.Holdout(train, test)
	}
	aiMu.Lock()
	searchIdx, catModel, catEval, catTrainN, catTestN = idx, model, ev, len(train), len(test)
	searchSnapshot = snapshot
	textBuiltAt, textBuildMs = time.Now(), time.Since(start).Milliseconds()
	aiMu.Unlock()
}

// ---------- Pencarian ----------

// rankedSearch — hasil BM25; ok=false bila indeks belum siap (pencarian memakai LIKE seperti dulu).
func rankedSearch(q string) (nlp.SearchResult, time.Time, bool) {
	aiMu.RLock()
	idx, snap := searchIdx, searchSnapshot
	aiMu.RUnlock()
	if idx == nil {
		return nlp.SearchResult{}, snap, false
	}
	return idx.Search(q, 10000), snap, true
}

// freshMatches — berita yang terbit/diubah sesudah indeks dibangun (indeks diperbarui di latar belakang
// beberapa detik kemudian) dicocokkan dengan pencarian teks biasa agar langsung bisa ditemukan.
func freshMatches(c *fiber.Ctx, since time.Time) []uint {
	var ids []uint
	if since.IsZero() {
		return ids
	}
	newsQueryFilters(c, database.DB.Model(&models.Article{})).
		Where("updated_at >= ?", since).Order("created_at desc, id desc").Limit(50).Pluck("id", &ids)
	return ids
}

// searchNewsRanked — GET /api/news?q= untuk pengunjung: urut relevansi (BM25), tetap memakai filter kategori/tag.
func searchNewsRanked(c *fiber.Ctx, res nlp.SearchResult, snapshot time.Time, limit, offset int) error {
	c.Set("X-Search-Engine", "bm25")
	articles := make([]models.Article, 0)
	// berita baru yang cocok tapi belum masuk indeks: tampil paling atas
	if fresh := freshMatches(c, snapshot); len(fresh) > 0 {
		seen := make(map[uint]bool, len(res.IDs))
		for _, id := range res.IDs {
			seen[id] = true
		}
		extra := make([]uint, 0, len(fresh))
		for _, id := range fresh {
			if !seen[id] {
				extra = append(extra, id)
			}
		}
		if len(extra) > 0 {
			res.IDs = append(extra, res.IDs...)
			res.Corrected = "" // kata aslinya ditemukan pada berita baru
		}
	}
	if res.Corrected != "" {
		c.Set("X-Search-Corrected", url.QueryEscape(res.Corrected))
	}
	if len(res.IDs) == 0 {
		c.Set("X-Total-Count", "0")
		return c.JSON(articles)
	}
	c.Locals("bm25", true) // newsQueryFilters tidak menambah LIKE
	var allowed []uint
	if err := newsQueryFilters(c, database.DB.Model(&models.Article{})).Where("id IN ?", res.IDs).Pluck("id", &allowed).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal mencari berita."})
	}
	ok := make(map[uint]bool, len(allowed))
	for _, id := range allowed {
		ok[id] = true
	}
	ordered := make([]uint, 0, len(allowed))
	for _, id := range res.IDs {
		if ok[id] {
			ordered = append(ordered, id)
		}
	}
	c.Set("X-Total-Count", itoa(len(ordered)))
	if offset >= len(ordered) {
		return c.JSON(articles)
	}
	page := ordered[offset:min(offset+limit, len(ordered))]
	q := database.DB.Where("id IN ?", page)
	if c.Query("lite") == "1" {
		q = q.Omit("content")
	}
	var found []models.Article
	if err := q.Find(&found).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal mencari berita."})
	}
	byID := make(map[uint]models.Article, len(found))
	for _, a := range found {
		byID[a.ID] = a
	}
	for _, id := range page {
		if a, exists := byID[id]; exists {
			articles = append(articles, a)
		}
	}
	attachCategories(articles)
	return c.JSON(articles)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

// ---------- Sentimen komentar ----------

// trainSentiment melatih ulang Naive Bayes dari data awal + komentar yang labelnya dikoreksi admin.
func trainSentiment() {
	var labeled []models.Comment
	if err := database.DB.Select("id", "content", "sentiment_label").Where("sentiment_label <> ''").Find(&labeled).Error; err != nil {
		log.Println("Sentimen: gagal membaca koreksi admin:", err)
	}
	data := append([]nlp.Example{}, nlp.SentimentSeed...)
	for _, cm := range labeled {
		data = append(data, nlp.Example{Features: nlp.SentimentFeatures(cm.Content), Label: cm.SentimentLabel, Text: cm.Content})
	}
	model := nlp.TrainNaiveBayes(data)
	ev := nlp.CrossValidate(data, 5)
	lex := nlp.EvaluateFunc("kamus kata (metode lama)", data, func(e nlp.Example) string { return AnalyzeSentiment(e.Text).Sentiment })
	aiMu.Lock()
	sentModel, sentEval, sentLexEval, sentSeedN, sentAdminN = model, ev, lex, len(nlp.SentimentSeed), len(labeled)
	aiMu.Unlock()
}

// AnalyzeComment — sentimen komentar dengan Naive Bayes; kata kasar tetap ditandai lewat kamus kata.
func AnalyzeComment(text string) SentimentResult {
	lex := AnalyzeSentiment(text)
	aiMu.RLock()
	model := sentModel
	aiMu.RUnlock()
	features := nlp.SentimentFeatures(text)
	if model == nil || model.Known(features) == 0 {
		return lex // model tidak mengenali satu kata pun → pakai kamus kata
	}
	probs := map[string]float64{}
	preds := model.Predict(features)
	for _, p := range preds {
		probs[p.Label] = p.Prob
	}
	res := SentimentResult{Sentiment: preds[0].Label, Score: math.Round((probs["positive"]-probs["negative"])*100) / 100, IsFlagged: lex.IsFlagged}
	if lex.IsFlagged {
		res.Sentiment = "negative"
		if res.Score > -0.5 {
			res.Score = -0.5
		}
	}
	return res
}

var sentimentLabels = map[string]string{"positive": "Positif", "neutral": "Netral", "negative": "Negatif"}

// LabelComment — PUT /api/admin/comments/:id/label {label: positive|neutral|negative|""}
// Admin mengoreksi sentimen; koreksi menjadi data latih dan model langsung dilatih ulang.
func LabelComment(c *fiber.Ctx) error {
	var in struct {
		Label string `json:"label"`
	}
	if err := c.BodyParser(&in); err != nil || (in.Label != "" && sentimentLabels[in.Label] == "") {
		return c.Status(400).JSON(fiber.Map{"message": "Label harus positive, neutral, negative, atau kosong."})
	}
	var cm models.Comment
	if err := database.DB.First(&cm, c.Params("id")).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "Komentar tidak ditemukan."})
	}
	updates := map[string]interface{}{"sentiment_label": in.Label}
	if in.Label != "" {
		updates["sentiment"] = in.Label
	}
	if err := database.DB.Model(&models.Comment{}).Where("id = ?", cm.ID).Updates(updates).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal menyimpan label."})
	}
	trainSentiment()
	if in.Label == "" { // koreksi dibatalkan → nilai ulang dengan model terbaru
		r := AnalyzeComment(cm.Content)
		database.DB.Model(&models.Comment{}).Where("id = ?", cm.ID).Updates(map[string]interface{}{"sentiment": r.Sentiment, "sentiment_score": r.Score})
		in.Label = r.Sentiment
	}
	detail := "label sentimen dikoreksi menjadi " + sentimentLabels[in.Label]
	logActivity(c, "ubah", "komentar", cm.ID, truncateRunes(cm.Content, 80), detail)
	aiMu.RLock()
	ev := sentEval
	aiMu.RUnlock()
	return c.JSON(fiber.Map{"id": cm.ID, "sentiment": in.Label, "sentiment_label": updates["sentiment_label"], "accuracy": ev.Accuracy})
}

func truncateRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}

// ReanalyzeComments — POST /api/admin/comments/reanalyze: nilai ulang semua komentar yang belum dikoreksi admin.
func ReanalyzeComments(c *fiber.Ctx) error {
	var list []models.Comment
	if err := database.DB.Select("id", "content", "sentiment", "sentiment_score", "is_flagged").Where("sentiment_label = ''").Find(&list).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Gagal membaca komentar."})
	}
	changed := 0
	for _, cm := range list {
		r := AnalyzeComment(cm.Content)
		if r.Sentiment != cm.Sentiment || r.Score != cm.SentimentScore || r.IsFlagged != cm.IsFlagged {
			database.DB.Model(&models.Comment{}).Where("id = ?", cm.ID).Updates(map[string]interface{}{"sentiment": r.Sentiment, "sentiment_score": r.Score, "is_flagged": r.IsFlagged})
			changed++
		}
	}
	logActivity(c, "ubah", "komentar", 0, "Analisis ulang sentimen", itoa(changed)+" dari "+itoa(len(list))+" komentar berubah")
	return c.JSON(fiber.Map{"total": len(list), "changed": changed})
}

// TrySentiment — POST /api/admin/ai/sentiment {text}: bandingkan Naive Bayes dengan kamus kata.
func TrySentiment(c *fiber.Ctx) error {
	var in struct {
		Text string `json:"text"`
	}
	if err := c.BodyParser(&in); err != nil || strings.TrimSpace(in.Text) == "" || len([]rune(in.Text)) > 2000 {
		return c.Status(400).JSON(fiber.Map{"message": "Tulis kalimat (maksimal 2000 karakter)."})
	}
	aiMu.RLock()
	model := sentModel
	aiMu.RUnlock()
	features := nlp.SentimentFeatures(in.Text)
	var preds []nlp.Prediction
	if model != nil {
		preds = model.Predict(features)
	}
	return c.JSON(fiber.Map{"features": features, "naiveBayes": preds, "final": AnalyzeComment(in.Text), "lexicon": AnalyzeSentiment(in.Text)})
}

// ---------- Asisten penulisan ----------

// AssistNews — POST /api/news/assist {title, content, tags, excludeId} (staf redaksi)
// Ringkasan (TextRank), saran kategori (Naive Bayes), saran tag (k-NN), dan berita mirip (cosine).
func AssistNews(c *fiber.Ctx) error {
	var in struct {
		Title     string `json:"title"`
		Content   string `json:"content"`
		Tags      string `json:"tags"`
		ExcludeID uint   `json:"excludeId"`
	}
	if err := c.BodyParser(&in); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": "Input tidak valid."})
	}
	if len(in.Content) > 2_000_000 {
		return c.Status(400).JSON(fiber.Map{"message": "Isi terlalu panjang."})
	}
	plain := nlp.PlainText(in.Content)
	out := fiber.Map{"summary": "", "categories": []fiber.Map{}, "tags": []fiber.Map{}, "duplicates": []fiber.Map{}}
	if len([]rune(plain)) >= 80 {
		out["summary"] = nlp.Summarize(plain, 2, 260)
	}
	// skor keterbacaan (paragraf dipertahankan sebagai baris, lihat nlp/readability.go)
	if len(strings.Fields(plain)) >= 30 {
		out["readability"] = nlp.ReadabilityOf(plain)
	}
	if strings.TrimSpace(in.Title+plain) == "" {
		return c.JSON(out)
	}

	// Kategori: Naive Bayes, hanya kategori yang masih ada di situs
	aiMu.RLock()
	model, ev := catModel, catEval
	aiMu.RUnlock()
	if model != nil {
		var cats []models.Category
		database.DB.Select("name").Find(&cats)
		names := map[string]string{}
		for _, ct := range cats {
			names[strings.ToLower(ct.Name)] = ct.Name
		}
		list := []fiber.Map{}
		for _, p := range model.Predict(categoryFeatures(in.Title, in.Tags, plain)) {
			if name, ok := names[strings.ToLower(p.Label)]; ok {
				list = append(list, fiber.Map{"name": name, "prob": math.Round(p.Prob*1000) / 1000})
				if len(list) == 3 {
					break
				}
			}
		}
		out["categories"] = list
	}
	if ev != nil {
		out["categoryAccuracy"] = fiber.Map{"top1": ev.Accuracy, "top3": ev.Top3, "tested": ev.Samples}
	}

	// Tag (k-NN) & berita mirip (cosine) dari vektor TF-IDF
	if idx := currentIndex(); idx != nil {
		vec := idx.vectorize(in.Title, in.Tags, "", in.Content)
		near := sortedNear(idx, vec, in.ExcludeID, 0.05)
		// prediksi pembaca 7 hari pertama dari berita mirip (lihat forecast.go)
		if len([]rune(plain)) >= 200 {
			out["forecast"] = forecastFor(idx, near)
		}
		if len(near) > 15 {
			near = near[:15]
		}
		have := map[string]bool{}
		for _, t := range strings.Split(in.Tags, ",") {
			if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
				have[t] = true
			}
		}
		score := map[string]float64{}
		shown := map[string]string{}
		dups := []fiber.Map{}
		for _, n := range near {
			d := idx.docs[n.id]
			if n.sim >= duplicateThreshold && len(dups) < 3 {
				dups = append(dups, fiber.Map{"id": n.id, "title": d.Title, "slug": d.Slug, "similarity": math.Round(n.sim*100) / 100})
			}
			for _, t := range strings.Split(d.Tags, ",") {
				t = strings.TrimSpace(t)
				key := strings.ToLower(t)
				if key == "" || have[key] || len([]rune(key)) > 40 {
					continue
				}
				score[key] += n.sim
				if shown[key] == "" {
					shown[key] = t
				}
			}
		}
		keys := make([]string, 0, len(score))
		for k := range score {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			return score[keys[i]] > score[keys[j]] || (score[keys[i]] == score[keys[j]] && keys[i] < keys[j])
		})
		if len(keys) > 8 {
			keys = keys[:8]
		}
		tags := []fiber.Map{}
		for _, k := range keys {
			tags = append(tags, fiber.Map{"tag": shown[k], "score": math.Round(score[k]/score[keys[0]]*100) / 100})
		}
		out["tags"] = tags
		out["duplicates"] = dups
	}
	return c.JSON(out)
}

// Kemiripan isi (cosine TF-IDF) di atas nilai ini dianggap berita yang sama/hampir sama.
const duplicateThreshold = 0.6

// ---------- Urutan poster: Thompson Sampling ----------

// bannerArms — tayang & klik 30 hari terakhir per poster.
func bannerArms(ids []uint) map[uint]nlp.Arm {
	arms := map[uint]nlp.Arm{}
	for _, id := range ids {
		arms[id] = nlp.Arm{ID: id}
	}
	if len(ids) == 0 {
		return arms
	}
	var rows []struct {
		BannerID uint
		Views    int64
		Clicks   int64
	}
	since := time.Now().In(wib).AddDate(0, 0, -30).Format("2006-01-02")
	database.DB.Model(&models.BannerStat{}).Select("banner_id, SUM(views) AS views, SUM(clicks) AS clicks").
		Where("banner_id IN ? AND day >= ?", ids, since).Group("banner_id").Scan(&rows)
	for _, r := range rows {
		arms[r.BannerID] = nlp.Arm{ID: r.BannerID, Views: r.Views, Clicks: r.Clicks}
	}
	return arms
}

// orderBannersThompson mengurutkan poster di setiap posisi (kecuali carousel yang urutannya diatur admin)
// dengan Thompson Sampling: poster yang lebih sering diklik lebih sering di depan, poster baru tetap kebagian.
func orderBannersThompson(list []models.Banner) []models.Banner {
	if len(list) < 2 {
		return list
	}
	ids := make([]uint, len(list))
	for i, b := range list {
		ids[i] = b.ID
	}
	arms := bannerArms(ids)
	groups := map[string][]models.Banner{}
	var order []string
	for _, b := range list {
		if _, seen := groups[b.Placement]; !seen {
			order = append(order, b.Placement)
		}
		groups[b.Placement] = append(groups[b.Placement], b)
	}
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	out := make([]models.Banner, 0, len(list))
	for _, p := range order {
		g := groups[p]
		if p == "carousel" || len(g) < 2 {
			out = append(out, g...)
			continue
		}
		ga := make([]nlp.Arm, len(g))
		byID := map[uint]models.Banner{}
		for i, b := range g {
			ga[i] = arms[b.ID]
			byID[b.ID] = b
		}
		for _, id := range nlp.ThompsonOrder(ga, rng) {
			out = append(out, byID[id])
		}
	}
	return out
}

// ---------- Ringkasan semua algoritma (halaman Algoritma di dashboard) ----------

// GetAIStatus — GET /api/admin/ai (Admin)
func GetAIStatus(c *fiber.Ctx) error {
	aiMu.RLock()
	idx, cm, ce, ctr, cte, built, buildMs := searchIdx, catModel, catEval, catTrainN, catTestN, textBuiltAt, textBuildMs
	sm, se, sl, seedN, adminN := sentModel, sentEval, sentLexEval, sentSeedN, sentAdminN
	aiMu.RUnlock()

	out := fiber.Map{}
	if idx != nil {
		docs, terms := idx.Size()
		out["search"] = fiber.Map{"docs": docs, "terms": terms, "builtAt": built, "buildMs": buildMs}
	}
	if cm != nil {
		out["category"] = fiber.Map{"train": ctr, "test": cte, "classes": len(cm.Labels), "vocab": cm.Vocab(), "evaluation": ce}
	}
	if sm != nil {
		var counts []struct {
			Sentiment string
			N         int
		}
		database.DB.Model(&models.Comment{}).Select("sentiment, COUNT(*) AS n").Group("sentiment").Scan(&counts)
		dist := map[string]int{}
		for _, r := range counts {
			dist[r.Sentiment] = r.N
		}
		out["sentiment"] = fiber.Map{"seed": seedN, "admin": adminN, "total": seedN + adminN, "vocab": sm.Vocab(), "evaluation": se, "lexicon": sl, "distribution": dist}
	}
	if ri := currentIndex(); ri != nil {
		out["recommend"] = fiber.Map{"docs": len(ri.vecs), "terms": len(ri.terms)}
	}
	for k, v := range readerSignalsStatus() { // kualitas baca & Trending naik daun (reader_signals.go)
		out[k] = v
	}

	// Poster aktif per posisi: perkiraan CTR & peluang menjadi yang terbaik
	now := time.Now()
	var banners []models.Banner
	database.DB.Where("is_active = ?", true).Where("(start_at IS NULL OR start_at <= ?) AND (end_at IS NULL OR end_at > ?)", now, now).Order("id").Find(&banners)
	ids := make([]uint, len(banners))
	for i, b := range banners {
		ids[i] = b.ID
	}
	arms := bannerArms(ids)
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	byPlace := map[string][]models.Banner{}
	for _, b := range banners {
		byPlace[b.Placement] = append(byPlace[b.Placement], b)
	}
	places := []fiber.Map{}
	for _, p := range []string{"header", "tengah", "kiri", "kanan", "konten", "carousel"} {
		g := byPlace[p]
		if len(g) == 0 {
			continue
		}
		ga := make([]nlp.Arm, len(g))
		for i, b := range g {
			ga[i] = arms[b.ID]
		}
		prior := nlp.EmpiricalPrior(ga)
		chance := nlp.ChanceBest(ga, 4000, rng)
		rows := []fiber.Map{}
		for i, b := range g {
			a := ga[i]
			ctr := 0.0
			if a.Views > 0 {
				ctr = float64(a.Clicks) / float64(a.Views)
			}
			rows = append(rows, fiber.Map{"id": b.ID, "title": b.Title, "views": a.Views, "clicks": a.Clicks, "ctr": ctr, "meanCtr": a.MeanCTR(prior), "chanceBest": chance[b.ID]})
		}
		places = append(places, fiber.Map{"placement": p, "thompson": p != "carousel", "banners": rows})
	}
	out["banners"] = places
	return c.JSON(out)
}
