package nlp

import (
	"math"
	"sort"
	"time"
)

// ---------- Pengelompokan peristiwa (Topic Detection & Tracking, "leader–centroid" daring) ----------
//
// Berita diproses urut waktu terbit. Setiap berita dibandingkan (cosine) dengan pusat (centroid)
// kelompok yang masih "aktif" — anggota terakhirnya terbit paling lama `window` sebelumnya.
// Bila kemiripan tertinggi ≥ tau, berita bergabung dan pusat kelompok diperbarui;
// bila tidak, berita membuka kelompok baru. Peristiwa yang terus diberitakan tetap aktif
// selama jeda antar-beritanya tidak melebihi `window`.

type StoryItem struct {
	ID  uint
	At  time.Time
	Vec map[int]float64 // vektor TF-IDF ternormalisasi
}

type storyCluster struct {
	sum     map[int]float64 // jumlah vektor anggota
	norm    float64
	members []int
	last    time.Time
}

func (c *storyCluster) add(i int, it StoryItem) {
	for t, w := range it.Vec {
		c.sum[t] += w
	}
	var n float64
	for _, w := range c.sum {
		n += w * w
	}
	c.norm = math.Sqrt(n)
	c.members = append(c.members, i)
	if it.At.After(c.last) {
		c.last = it.At
	}
}

func (c *storyCluster) cosine(v map[int]float64) float64 {
	if c.norm == 0 {
		return 0
	}
	var s float64
	for t, w := range v {
		s += w * c.sum[t]
	}
	return s / c.norm
}

// ClusterStories mengembalikan kelompok (indeks ke items, urut waktu) yang beranggota ≥ minSize.
func ClusterStories(items []StoryItem, tau float64, window time.Duration, minSize int) [][]int {
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return items[order[a]].At.Before(items[order[b]].At) })

	var all []*storyCluster
	var active []*storyCluster
	for _, i := range order {
		it := items[i]
		if len(it.Vec) == 0 {
			continue
		}
		// buang kelompok yang sudah tidak aktif
		keep := active[:0]
		for _, c := range active {
			if it.At.Sub(c.last) <= window {
				keep = append(keep, c)
			}
		}
		active = keep
		var best *storyCluster
		bestSim := tau
		for _, c := range active {
			if s := c.cosine(it.Vec); s >= bestSim {
				best, bestSim = c, s
			}
		}
		if best == nil {
			best = &storyCluster{sum: map[int]float64{}}
			all = append(all, best)
			active = append(active, best)
		}
		best.add(i, it)
	}
	var out [][]int
	for _, c := range all {
		if len(c.members) >= minSize {
			out = append(out, c.members)
		}
	}
	return out
}
