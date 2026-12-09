package handlers

import (
	"sync"

	"news-portal-backend/models"
	"news-portal-backend/nlp"
)

// ---------- Inti berita (TextRank) untuk pembaca ----------
// Disimpan per ID beserta waktu ubahnya, jadi dihitung ulang otomatis begitu berita disunting
// dan cache tidak pernah lebih banyak dari jumlah berita.

type keyPointsEntry struct {
	updated int64
	points  []string
}

var keyPointsCache sync.Map // id → keyPointsEntry

const keyPointsCount = 3

func articleKeyPoints(a *models.Article) []string {
	updated := a.UpdatedAt.UnixNano()
	if v, ok := keyPointsCache.Load(a.ID); ok && v.(keyPointsEntry).updated == updated {
		return v.(keyPointsEntry).points
	}
	kp := nlp.KeyPoints(nlp.PlainText(a.Content), keyPointsCount)
	if kp == nil {
		kp = []string{}
	}
	keyPointsCache.Store(a.ID, keyPointsEntry{updated, kp})
	return kp
}

// articleWithKeyPoints — bentuk JSON halaman baca: semua kolom berita + keyPoints.
type articleWithKeyPoints struct {
	models.Article
	KeyPoints []string `json:"keyPoints"`
}
