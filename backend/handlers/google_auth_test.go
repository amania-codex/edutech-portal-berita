package handlers

import "testing"

func TestSafeNextHanyaJalurSitus(t *testing.T) {
	cases := map[string]string{
		"/berita/abc":           "/berita/abc",
		"/dashboard?x=1":        "/dashboard?x=1",
		"//situs-jahat.com":     "",
		"https://situs-jahat":   "",
		`/\situs-jahat.com`:     "",
		"/a\r\nSet-Cookie: x=1": "",
		"":                      "",
	}
	for in, want := range cases {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, ingin %q", in, got, want)
		}
	}
}

func TestAlamatGoogleDariEnv(t *testing.T) {
	t.Setenv("GOOGLE_REDIRECT_URL", "")
	t.Setenv("SITE_URL", "https://edutechid.com/")
	if got := googleRedirectURL(); got != "https://edutechid.com/api/auth/google/callback" {
		t.Fatalf("redirect produksi = %q", got)
	}
	if got := frontendURL(); got != "https://edutechid.com" {
		t.Fatalf("frontend produksi = %q", got)
	}
	t.Setenv("SITE_URL", "")
	t.Setenv("PORT", "3000")
	t.Setenv("FRONTEND_URL", "")
	if got := googleRedirectURL(); got != "http://localhost:3000/api/auth/google/callback" {
		t.Fatalf("redirect lokal = %q", got)
	}
	if got := frontendURL(); got != "http://localhost:4321" {
		t.Fatalf("frontend lokal = %q", got)
	}
}
