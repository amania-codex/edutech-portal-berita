package handlers

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/disintegration/imaging"
)

// Foto WebP (umum dari HP/internet) harus bisa diunggah, bukan ditolak "Gagal membaca format gambar".
func TestUploadDecodesWebp(t *testing.T) {
	files, _ := filepath.Glob("../public/uploads/wp/*/*/*.webp")
	if len(files) == 0 {
		t.Skip("tidak ada contoh WebP")
	}
	f, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := imaging.Decode(f)
	if err != nil || img.Bounds().Dx() == 0 {
		t.Fatalf("WebP tidak terbaca: %v", err)
	}
}
