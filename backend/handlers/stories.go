package handlers

import (
	"sort"
	"strings"
	"time"

	"news-portal-backend/database"
	"news-portal-backend/models"
	"news-portal-backend/nlp"

	"github.com/gofiber/fiber/v2"
)

// ---------- Pengelompokan peristiwa: "Ikuti perkembangan" ----------
// Berita-berita tentang satu peristiwa yang sama (mis. kasus yang diberitakan berhari-hari)
// dikelompokkan dari vektor TF-IDF indeks rekomendasi — lihat nlp/stories.go.

const (
	storyTau     = 0.30               // ambang kemiripan (dituning pada arsip ±2.800 berita)
	storyWindow  = 7 * 24 * time.Hour // peristiwa aktif selama jeda antar-beritanya ≤ 7 hari
	storyMinSize = 3
	storyMaxShow = 10
)

type storyInfo struct {
	ID      int
	Label   string
	Members []uint // urut waktu terbit
}

// buildStories mengelompokkan seluruh berita dalam indeks menjadi peristiwa.
func buildStories(idx *recIndex) ([]storyInfo, map[uint]int) {
	items := make([]nlp.StoryItem, 0, len(idx.docs))
	for id, d := range idx.docs {
		items = append(items, nlp.StoryItem{ID: id, At: d.Created, Vec: idx.vecs[id]})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID }) // hasil stabil
	clusters := nlp.ClusterStories(items, storyTau, storyWindow, storyMinSize)
	stories := make([]storyInfo, 0, len(clusters))
	of := map[uint]int{}
	for k, c := range clusters {
		ids := make([]uint, len(c))
		for i, m := range c {
			ids[i] = items[m].ID
			of[items[m].ID] = k
		}
		stories = append(stories, storyInfo{ID: k, Label: storyLabel(idx, ids), Members: ids})
	}
	return stories, of
}

// storyLabel: tag yang dipakai mayoritas anggota (≥ 60%), atau judul berita yang paling
// mewakili kelompok (paling mirip dengan pusatnya).
func storyLabel(idx *recIndex, ids []uint) string {
	count := map[string]int{}
	shown := map[string]string{}
	for _, id := range ids {
		seen := map[string]bool{}
		for _, t := range strings.Split(idx.docs[id].Tags, ",") {
			t = strings.TrimSpace(t)
			k := strings.ToLower(t)
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			count[k]++
			if shown[k] == "" {
				shown[k] = t
			}
		}
	}
	bestTag, bestN := "", 0
	for k, n := range count {
		if n > bestN || (n == bestN && k < bestTag) {
			bestTag, bestN = k, n
		}
	}
	if bestN >= 2 && float64(bestN) >= 0.6*float64(len(ids)) {
		return tidyTag(shown[bestTag])
	}
	centroid := map[int]float64{}
	for _, id := range ids {
		for t, w := range idx.vecs[id] {
			centroid[t] += w
		}
	}
	var rep uint
	best := -1.0
	for _, id := range ids {
		var s float64
		for t, w := range idx.vecs[id] {
			s += w * centroid[t]
		}
		if s > best {
			rep, best = id, s
		}
	}
	return idx.docs[rep].Title
}

// tidyTag: tag yang ditulis huruf kecil semua dirapikan ("bnnk purbalingga" → "BNNK Purbalingga").
func tidyTag(t string) string {
	if t != strings.ToLower(t) {
		return t
	}
	words := strings.Fields(t)
	for i, w := range words {
		r := []rune(w)
		switch {
		case nlp.IsStopword(w) && i > 0:
			// kata sambung tetap huruf kecil ("di", "dan")
		case !nlp.IsStopword(w) && (!strings.ContainsAny(w, "aiueo") || len(r) <= 3):
			words[i] = strings.ToUpper(w) // singkatan: MPLS, BNNK, JB, KPU
		default:
			words[i] = strings.ToUpper(string(r[0])) + string(r[1:])
		}
	}
	return strings.Join(words, " ")
}

// storyOf — peristiwa tempat sebuah berita berada (nil bila tidak ada).
func (idx *recIndex) storyOf(id uint) *storyInfo {
	if k, ok := idx.storyIdx[id]; ok {
		return &idx.stories[k]
	}
	return nil
}

// GetNewsStory — GET /api/news/:id/story: linimasa peristiwa untuk "Ikuti perkembangan".
func GetNewsStory(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return c.Status(404).JSON(fiber.Map{"message": "Berita tidak ditemukan."})
	}
	idx := currentIndex()
	if idx == nil {
		return c.JSON(fiber.Map{"story": nil})
	}
	st := idx.storyOf(uint(id))
	if st == nil {
		return c.JSON(fiber.Map{"story": nil})
	}
	// tampilkan paling banyak 10 berita terbaru dari peristiwa ini, tetapi berita yang sedang dibaca selalu ikut
	ids := st.Members
	if len(ids) > storyMaxShow {
		pos := 0
		for i, m := range ids {
			if m == uint(id) {
				pos = i
			}
		}
		start := len(ids) - storyMaxShow
		if pos < start {
			start = pos
		}
		ids = ids[start : start+storyMaxShow]
	}
	var rows []models.Article
	database.DB.Select("id", "slug", "title", "created_at").Where("id IN ? AND is_published = ?", ids, true).Find(&rows)
	byID := map[uint]models.Article{}
	for _, a := range rows {
		byID[a.ID] = a
	}
	items := []fiber.Map{}
	for _, m := range ids {
		if a, ok := byID[m]; ok {
			items = append(items, fiber.Map{"id": a.ID, "slug": a.Slug, "title": a.Title, "createdAt": a.CreatedAt, "current": a.ID == uint(id)})
		}
	}
	if len(items) < 2 {
		return c.JSON(fiber.Map{"story": nil})
	}
	first, last := idx.docs[st.Members[0]].Created, idx.docs[st.Members[len(st.Members)-1]].Created
	return c.JSON(fiber.Map{"story": fiber.Map{
		"id": st.ID, "label": st.Label, "size": len(st.Members), "firstAt": first, "lastAt": last, "items": items,
	}})
}

// storiesStatus — ringkasan untuk halaman Algoritma: peristiwa terbaru.
func storiesStatus() fiber.Map {
	idx := currentIndex()
	if idx == nil {
		return fiber.Map{"count": 0, "articles": 0, "recent": []fiber.Map{}}
	}
	n := 0
	for _, s := range idx.stories {
		n += len(s.Members)
	}
	list := append([]storyInfo(nil), idx.stories...)
	lastAt := func(s storyInfo) time.Time { return idx.docs[s.Members[len(s.Members)-1]].Created }
	sort.Slice(list, func(i, j int) bool { return lastAt(list[i]).After(lastAt(list[j])) })
	recent := []fiber.Map{}
	for _, s := range list {
		if len(recent) >= 6 {
			break
		}
		last := s.Members[len(s.Members)-1]
		recent = append(recent, fiber.Map{
			"label": s.Label, "size": len(s.Members), "firstAt": idx.docs[s.Members[0]].Created, "lastAt": lastAt(s),
			"latestId": last, "latestTitle": idx.docs[last].Title,
		})
	}
	return fiber.Map{"count": len(idx.stories), "articles": n, "tau": storyTau, "windowDays": int(storyWindow.Hours() / 24), "recent": recent}
}
