package nlp

import "math"

// ---------- Kualitas baca (waktu baca aktif + kedalaman gulir) ----------
//
// Jumlah klik saja mudah "dimenangkan" judul umpan klik: pembaca masuk lalu langsung pergi.
// Karena itu setiap kunjungan diberi skor kualitas 0..1 dari dua sinyal:
//   - waktu baca aktif (tab terlihat & pembaca masih berinteraksi), dibandingkan dengan perkiraan
//     waktu baca berita itu (200 kata/menit). Cukup 60% perkiraan untuk nilai penuh, karena banyak
//     pembaca membaca cepat/memindai.
//   - kedalaman gulir: seberapa jauh isi berita sudah terlihat (0 = baru judul, 1 = sampai akhir).
// Skor = 0,5 × waktu + 0,5 × kedalaman. Kunjungan < 5 detik dianggap pentalan (waktu = 0).

const bounceSeconds = 5

// ReadQuality — skor kualitas satu kunjungan (0..1). expectedSec = perkiraan waktu baca berita.
func ReadQuality(seconds, depth, expectedSec float64) float64 {
	depth = clamp01(depth)
	if expectedSec < 30 {
		expectedSec = 30
	}
	t := 0.0
	if seconds >= bounceSeconds {
		t = math.Min(1, seconds/(0.6*expectedSec))
	}
	return 0.5*t + 0.5*depth
}

// FullRead — dibaca tuntas: digulir sampai ≥80% isi dan waktu bacanya masuk akal
// (≥35% perkiraan, agar gulir cepat sampai bawah tidak terhitung).
func FullRead(seconds, depth, expectedSec float64) bool {
	if expectedSec < 30 {
		expectedSec = 30
	}
	return depth >= 0.8 && seconds >= 0.35*expectedSec
}

// SmoothedQuality — rata-rata kualitas dengan rata-rata Bayes: berita dengan sedikit data
// ditarik ke rata-rata situs (prior) dengan kekuatan setara k kunjungan. Tanpa ini, berita yang
// baru dibaca 1 orang sampai habis langsung dianggap "paling berkualitas".
func SmoothedQuality(sum float64, n int64, prior, k float64) float64 {
	if n <= 0 {
		return prior
	}
	return (sum + prior*k) / (float64(n) + k)
}

// QualityBoost — pengali peringkat dari kualitas relatif terhadap rata-rata situs, dibatasi
// 0,6..1,4 agar kualitas mengoreksi peringkat, bukan menggantikan relevansi/keramaian.
func QualityBoost(q, prior float64) float64 {
	if prior <= 0 || q <= 0 {
		return 1
	}
	return math.Max(0.6, math.Min(1.4, q/prior))
}

// InterestWeight — bobot satu bacaan dalam profil minat pembaca. Bacaan yang ditinggal cepat
// tetap dihitung sedikit (pembaca memang tertarik pada judulnya), yang dibaca tuntas bernilai penuh.
// q ≤ 0 berarti kualitasnya belum diketahui (mis. riwayat lama) → bobot netral.
func InterestWeight(q float64) float64 {
	if q <= 0 {
		return 0.65
	}
	return 0.3 + 0.7*clamp01(q)
}

func clamp01(x float64) float64 {
	if math.IsNaN(x) || x < 0 {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}
