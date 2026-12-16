package handlers

import (
	"io"
	"net/mail"
	"strings"
	"testing"
	"time"

	"news-portal-backend/models"
)

func TestEdisiPagiHanyaPadaJamKirim(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 17, h, m, 0, 0, wib) }
	for _, c := range []struct {
		now  time.Time
		want string
	}{
		{at(5, 59), ""}, {at(6, 0), "2026-12-17"}, {at(11, 59), "2026-12-17"}, {at(12, 0), ""}, {at(23, 0), ""},
		{at(6, 30).UTC(), "2026-12-17"}, // server berzona UTC (masih tanggal 16 di sana)
	} {
		if got := morningEdition(c.now, 6); got != c.want {
			t.Errorf("morningEdition(%s) = %q, ingin %q", c.now, got, c.want)
		}
	}
}

func TestJedaKirimUlangKonfirmasi(t *testing.T) {
	for count, want := range map[int]time.Duration{0: 10 * time.Minute, 1: 10 * time.Minute, 3: 40 * time.Minute, 8: 1280 * time.Minute, 99: 1280 * time.Minute} {
		if got := confirmWait(count); got != want {
			t.Errorf("confirmWait(%d) = %s, ingin %s", count, got, want)
		}
	}
}

func TestEmailEdisiAman(t *testing.T) {
	t.Setenv("SITE_URL", "https://edutechid.com/")
	t.Setenv("FRONTEND_URL", "")
	m, err := editionMail(models.NewsletterSubscriber{Email: "a@contoh.id", Token: "abc"}, []models.Article{
		{Title: "Guru <b>Juara</b>\r\nBcc: korban@contoh.id", Slug: "guru-juara", ImageURL: "/uploads/a.webp"},
	}, time.Date(2026, 12, 16, 23, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := buildMessage(mailConfig{From: "redaksi@contoh.id", Name: "EduTechID.com"}, m, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("Bcc") != "" {
		t.Error("judul berita bisa menyisipkan header email")
	}
	if got := msg.Header.Get("List-Unsubscribe"); got != "<https://edutechid.com/api/newsletter/berhenti?token=abc>" {
		t.Errorf("List-Unsubscribe = %q", got)
	}
	if body, _ := io.ReadAll(msg.Body); !strings.Contains(string(body), "text/plain") || !strings.Contains(string(body), "text/html") {
		t.Error("email harus punya versi teks dan HTML")
	}
	if strings.Contains(m.HTML, "<b>Juara") {
		t.Error("judul tidak di-escape")
	}
	for _, want := range []string{"17 Desember 2026", "https://edutechid.com/uploads/a.webp", "https://edutechid.com/berita/guru-juara", "https://edutechid.com/newsletter/berhenti?token=abc"} {
		if !strings.Contains(m.HTML, want) {
			t.Errorf("HTML tidak memuat %q", want)
		}
	}
}

func TestSandiGmailTanpaSpasi(t *testing.T) {
	t.Setenv("SMTP_HOST", "smtp.gmail.com")
	t.Setenv("SMTP_USER", "a@gmail.com")
	t.Setenv("SMTP_PASSWORD", "abcd efgh ijkl mnop")
	t.Setenv("MAIL_FROM", "")
	if c := loadMailConfig(); c.Password != "abcdefghijklmnop" || c.From != "a@gmail.com" || !c.ready() {
		t.Errorf("konfigurasi salah: %+v", c)
	}
}
