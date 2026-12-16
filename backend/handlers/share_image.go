package handlers

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"news-portal-backend/database"
	"news-portal-backend/models"

	"github.com/disintegration/imaging"
	"github.com/gofiber/fiber/v2"
)

// Gambar pratinjau saat berita dibagikan (WhatsApp, Facebook, Telegram, X).
// WhatsApp hanya menampilkan gambar besar bila fotonya mendatar dan ringan, dan tidak selalu
// membaca WebP. Karena itu foto utama dibuatkan salinan JPG 1200×630 di bawah 300 KB.
const (
	shareWidth    = 1200
	shareHeight   = 630
	shareMaxBytes = 290 * 1024
	shareKeep     = 500 // salinan terbaru yang disimpan; sisanya dibuat ulang bila diminta
	uploadsRoot   = "./public/uploads"
	shareFallback = "/logo/bagikan.png?v=2"
)

var shareMu sync.Mutex // satu gambar diolah pada satu waktu agar CPU server tidak habis

// GetShareImage — GET /api/news/:id/bagikan.jpg
func GetShareImage(c *fiber.Ctx) error {
	var article models.Article
	if err := database.DB.Select("id", "image_url").Where("id = ? AND is_published = ?", c.Params("id"), true).First(&article).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "Berita tidak ditemukan."})
	}
	src, ok := uploadFile(article.ImageURL)
	if !ok {
		return c.Redirect(shareFallback, fiber.StatusFound)
	}
	file, err := shareCopy(src, filepath.Join(uploadsRoot, "bagikan"))
	if err != nil {
		return c.Redirect(shareFallback, fiber.StatusFound)
	}
	c.Set(fiber.HeaderCacheControl, "public, max-age=604800")
	return c.SendFile(file)
}

// uploadFile mengubah alamat foto menjadi berkas di folder uploads; false bila fotonya di situs lain.
func uploadFile(imageURL string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(imageURL))
	if err != nil || !strings.HasPrefix(u.Path, "/uploads/") {
		return "", false
	}
	// path.Clean pada jalur berawalan "/" membuang semua "..", jadi tidak bisa keluar dari folder uploads
	rel := path.Clean("/" + strings.TrimPrefix(u.Path, "/uploads/"))
	if rel == "/" || strings.ContainsAny(rel, "\\\x00") {
		return "", false
	}
	return filepath.Join(uploadsRoot, filepath.FromSlash(rel)), true
}

// shareCopy mengembalikan salinan siap bagikan dari src, dibuat sekali lalu disimpan di dir.
func shareCopy(src, dir string) (string, error) {
	sum := sha1.Sum([]byte(filepath.ToSlash(src)))
	dest := filepath.Join(dir, hex.EncodeToString(sum[:])+".jpg")
	if _, err := os.Stat(dest); err == nil {
		return dest, nil
	}
	shareMu.Lock()
	defer shareMu.Unlock()
	if _, err := os.Stat(dest); err == nil { // selesai dibuat permintaan lain selagi menunggu
		return dest, nil
	}
	img, err := imaging.Open(src, imaging.AutoOrientation(true))
	if err != nil {
		return "", err
	}
	data, err := encodeShare(composeShare(img))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	// ditulis ke berkas sementara dulu supaya gambar setengah jadi tidak pernah terkirim
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return "", err
	}
	pruneShare(dir, shareKeep)
	return dest, nil
}

// composeShare menaruh foto di bidang 1200×630. Foto mendatar memenuhi bidang; poster dan foto tegak
// ditampilkan utuh di atas latar buram dari foto itu sendiri, supaya tulisannya tidak terpotong.
func composeShare(img image.Image) image.Image {
	b := img.Bounds()
	flat := imaging.Overlay(imaging.New(b.Dx(), b.Dy(), color.White), img, image.Point{}, 1) // PNG transparan
	ratio := float64(b.Dx()) / float64(b.Dy())
	if ratio >= 1.6 && ratio <= 2.3 {
		return imaging.Fill(flat, shareWidth, shareHeight, imaging.Center, imaging.Lanczos)
	}
	small := imaging.Blur(imaging.Fill(flat, shareWidth/10, shareHeight/10, imaging.Center, imaging.Box), 4)
	back := imaging.AdjustBrightness(imaging.Resize(small, shareWidth, shareHeight, imaging.Linear), -12)
	var front *image.NRGBA
	if ratio > float64(shareWidth)/shareHeight {
		front = imaging.Resize(flat, shareWidth, 0, imaging.Lanczos)
	} else {
		front = imaging.Resize(flat, 0, shareHeight, imaging.Lanczos)
	}
	return imaging.PasteCenter(back, front)
}

func encodeShare(img image.Image) ([]byte, error) {
	for quality := 84; quality >= 40; quality -= 11 {
		var buf bytes.Buffer
		if err := imaging.Encode(&buf, img, imaging.JPEG, imaging.JPEGQuality(quality)); err != nil {
			return nil, err
		}
		if buf.Len() <= shareMaxBytes || quality-11 < 40 {
			return buf.Bytes(), nil
		}
	}
	return nil, errors.New("gambar tidak bisa dikompres")
}

// pruneShare menyisakan sejumlah salinan terbaru agar folder tidak membesar terus.
func pruneShare(dir string, keep int) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.jpg"))
	if len(files) <= keep {
		return
	}
	age := make(map[string]int64, len(files))
	for _, f := range files {
		if st, err := os.Stat(f); err == nil {
			age[f] = st.ModTime().UnixNano()
		}
	}
	sort.Slice(files, func(i, j int) bool { return age[files[i]] > age[files[j]] })
	for _, f := range files[keep:] {
		os.Remove(f)
	}
}
