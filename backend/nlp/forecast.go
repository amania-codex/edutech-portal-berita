package nlp

import "sort"

// WeightedQuantile — kuantil q (0..1) dari vals berbobot weights (bobot ≤ 0 diabaikan).
// Dipakai prediksi pembaca naskah: berita yang lebih mirip berbobot lebih besar.
// Nilai diambil dari titik tengah bobot kumulatif tiap data, lalu diinterpolasi linear.
func WeightedQuantile(vals, weights []float64, q float64) float64 {
	type pt struct{ v, w float64 }
	pts := make([]pt, 0, len(vals))
	var total float64
	for i, v := range vals {
		if i < len(weights) && weights[i] > 0 {
			pts = append(pts, pt{v, weights[i]})
			total += weights[i]
		}
	}
	if len(pts) == 0 {
		return 0
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i].v < pts[j].v })
	if len(pts) == 1 {
		return pts[0].v
	}
	q = max(0, min(1, q))
	target := q * total
	var cum float64
	prevPos, prevVal := 0.0, pts[0].v
	for i, p := range pts {
		pos := cum + p.w/2 // titik tengah bobot data ke-i
		if target <= pos {
			if i == 0 {
				return p.v
			}
			return prevVal + (p.v-prevVal)*(target-prevPos)/(pos-prevPos)
		}
		cum += p.w
		prevPos, prevVal = pos, p.v
	}
	return pts[len(pts)-1].v
}
