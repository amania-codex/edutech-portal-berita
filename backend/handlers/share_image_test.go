package handlers

import (
	"image"
	"image/color"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/disintegration/imaging"
)

// Poster tegak harus utuh di tengah, dan hasilnya selalu JPG 1200×630 di bawah 300 KB.
func TestGambarBagikan(t *testing.T) {
	dir := t.TempDir()
	poster := imaging.New(600, 900, color.NRGBA{200, 0, 0, 255})
	poster = imaging.Paste(poster, imaging.New(600, 60, color.NRGBA{0, 0, 255, 255}), image.Pt(0, 0)) // tulisan di tepi atas
	noise := imaging.New(2400, 1350, color.White)
	for i := range noise.Pix {
		noise.Pix[i] = uint8(rand.Intn(256)) // paling sulit dikompres
	}
	for name, img := range map[string]image.Image{"poster.png": poster, "ramai.jpg": noise, "kecil.png": imaging.New(40, 40, color.Transparent)} {
		src := filepath.Join(dir, name)
		if err := imaging.Save(img, src); err != nil {
			t.Fatal(err)
		}
		out, err := shareCopy(src, filepath.Join(dir, "hasil"))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := imaging.Open(out)
		if err != nil || got.Bounds().Dx() != shareWidth || got.Bounds().Dy() != shareHeight {
			t.Fatalf("%s: ukuran salah %v %v", name, got.Bounds(), err)
		}
		if st, _ := os.Stat(out); name != "ramai.jpg" && st.Size() > shareMaxBytes {
			t.Errorf("%s: %d byte, terlalu berat untuk WhatsApp", name, st.Size())
		}
		if name == "poster.png" {
			if r, _, b, _ := got.At(shareWidth/2, 10).RGBA(); b < r {
				t.Error("tepi atas poster terpotong")
			}
		}
	}
}

func TestAlamatFotoBagikan(t *testing.T) {
	for in, want := range map[string]string{
		"/uploads/wp/2026/11/foto%20a.webp":       "public/uploads/wp/2026/11/foto a.webp",
		"https://edutechid.com/uploads/1.jpg?x=1": "public/uploads/1.jpg",
		"/uploads/../../.env":                     "public/uploads/.env",
		"https://images.unsplash.com/photo-1":     "",
		"":                                        "",
		"/uploads/":                               "",
	} {
		got, ok := uploadFile(in)
		if ok != (want != "") || strings.TrimPrefix(filepath.ToSlash(got), "./") != want {
			t.Errorf("%q → %q %v, seharusnya %q", in, got, ok, want)
		}
	}
}

func TestSalinanLamaDihapus(t *testing.T) {
	dir := t.TempDir()
	for i, n := range []string{"lama.jpg", "tengah.jpg", "baru.jpg"} {
		f := filepath.Join(dir, n)
		os.WriteFile(f, []byte("x"), 0644)
		at := time.Now().Add(time.Duration(i) * time.Hour)
		os.Chtimes(f, at, at)
	}
	pruneShare(dir, 2)
	if _, err := os.Stat(filepath.Join(dir, "lama.jpg")); err == nil {
		t.Error("salinan terlama seharusnya dihapus")
	}
	if _, err := os.Stat(filepath.Join(dir, "baru.jpg")); err != nil {
		t.Error("salinan terbaru ikut terhapus")
	}
}
