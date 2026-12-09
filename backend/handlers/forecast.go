package handlers

import (
	"math"
	"sort"
	"sync"
	"time"

	"news-portal-backend/database"
	"news-portal-backend/models"
	"news-portal-backend/nlp"

	"github.com/gofiber/fiber/v2"
)

// ---------- Prediksi pembaca naskah (bantuan editor) ----------
//
// Perkiraan jumlah pembaca 7 hari pertama sebuah naskah, dari berita terbit yang isinya paling
// mirip (k-NN, cosine TF-IDF): median berbobot kemiripan dari tayangan 7 hari pertama mereka,
// beserta rentang kuartil (25%–75%). Hanya berita yang terbit sesudah pencatatan tayangan harian
// dimulai dan sudah berumur ≥ 8 hari yang dipakai, agar minggu pertamanya tercatat utuh.
// Bila berita mirip yang punya data < 3, dipakai sebaran seluruh situs.

const (
	forecastDays         = 7
	forecastMinNeighbors = 3
	forecastMinSim       = 0.10
	forecastMinSite      = 5
	forecastCacheTTL     = 30 * time.Minute
)

type firstWeek struct {
	views   float64
	engaged float64
	quality float64 // jumlah skor kualitas baca
}

var forecastCache struct {
	sync.Mutex
	idx   *recIndex
	at    time.Time
	stats map[uint]firstWeek
}

// firstWeekStats — tayangan & kualitas baca 7 hari pertama setiap berita yang memenuhi syarat.
func firstWeekStats(idx *recIndex) map[uint]firstWeek {
	forecastCache.Lock()
	defer forecastCache.Unlock()
	if forecastCache.idx == idx && time.Since(forecastCache.at) < forecastCacheTTL {
		return forecastCache.stats
	}
	stats := map[uint]firstWeek{}
	var start string
	database.DB.Model(&models.ArticleDailyView{}).Select("MIN(day)").Scan(&start)
	if start != "" {
		cutoff := time.Now().AddDate(0, 0, -(forecastDays + 1))
		pubDay := map[uint]string{}
		ids := []uint{}
		for id, d := range idx.docs {
			day := d.Created.In(wib).Format("2006-01-02")
			if day >= start && d.Created.Before(cutoff) {
				pubDay[id] = day
				ids = append(ids, id)
			}
		}
		for lo := 0; lo < len(ids); lo += 1000 {
			chunk := ids[lo:min(lo+1000, len(ids))]
			var rows []models.ArticleDailyView
			database.DB.Select("article_id", "day", "views", "engaged", "quality_sum").Where("article_id IN ?", chunk).Find(&rows)
			for _, r := range rows {
				first := pubDay[r.ArticleID]
				t, err := time.ParseInLocation("2006-01-02", first, wib)
				if err != nil || r.Day < first || r.Day > t.AddDate(0, 0, forecastDays-1).Format("2006-01-02") {
					continue
				}
				s := stats[r.ArticleID]
				s.views += float64(r.Views)
				s.engaged += float64(r.Engaged)
				s.quality += r.QualitySum
				stats[r.ArticleID] = s
			}
			// berita tanpa satu pun tayangan di minggu pertamanya tetap dihitung (0 pembaca)
			for _, id := range chunk {
				if _, ok := stats[id]; !ok {
					stats[id] = firstWeek{}
				}
			}
		}
	}
	forecastCache.idx, forecastCache.at, forecastCache.stats = idx, time.Now(), stats
	return stats
}

// forecastFor — prediksi dari berita mirip (near: kemiripan dengan naskah, urut menurun).
func forecastFor(idx *recIndex, near []candidate) fiber.Map {
	stats := firstWeekStats(idx)
	if len(stats) < forecastMinSite {
		return fiber.Map{"basis": "kosong", "samples": len(stats), "days": forecastDays}
	}
	var siteVals, siteW []float64
	var siteQ, siteE float64
	for _, s := range stats {
		siteVals = append(siteVals, s.views)
		siteW = append(siteW, 1)
		siteQ += s.quality
		siteE += s.engaged
	}
	siteMedian := nlp.WeightedQuantile(siteVals, siteW, 0.5)

	var vals, w []float64
	var nQ, nE float64
	examples := []fiber.Map{}
	for _, n := range near {
		s, ok := stats[n.id]
		if !ok || n.sim < forecastMinSim {
			continue
		}
		vals = append(vals, s.views)
		w = append(w, n.sim)
		nQ += s.quality * n.sim
		nE += s.engaged * n.sim
		if len(examples) < 3 {
			d := idx.docs[n.id]
			examples = append(examples, fiber.Map{"title": d.Title, "slug": d.Slug, "views": int(s.views), "similarity": math.Round(n.sim*100) / 100})
		}
	}
	out := fiber.Map{"days": forecastDays, "siteMedian": int(math.Round(siteMedian)), "siteSamples": len(stats)}
	if siteE > 0 {
		out["siteQuality"] = math.Round(siteQ/siteE*100) / 100
	}
	if len(vals) >= forecastMinNeighbors {
		out["basis"], out["samples"], out["examples"] = "mirip", len(vals), examples
		if nE > 0 {
			out["quality"] = math.Round(nQ/nE*100) / 100
		}
	} else {
		vals, w = siteVals, siteW
		out["basis"], out["samples"], out["examples"] = "situs", len(vals), []fiber.Map{}
	}
	med := nlp.WeightedQuantile(vals, w, 0.5)
	out["median"] = int(math.Round(med))
	out["low"] = int(math.Round(nlp.WeightedQuantile(vals, w, 0.25)))
	out["high"] = int(math.Round(nlp.WeightedQuantile(vals, w, 0.75)))
	if siteMedian > 0 {
		out["ratio"] = math.Round(med/siteMedian*100) / 100
	}
	return out
}

// sortedNear — kemiripan naskah dengan seluruh berita terbit, urut menurun (dipakai AssistNews).
func sortedNear(idx *recIndex, vec map[int]float64, exclude uint, minSim float64) []candidate {
	var near []candidate
	for id, s := range idx.scoreVec(vec) {
		if id != exclude && s > minSim {
			near = append(near, candidate{id: id, sim: s})
		}
	}
	sort.Slice(near, func(i, j int) bool { return near[i].sim > near[j].sim || (near[i].sim == near[j].sim && near[i].id < near[j].id) })
	return near
}
