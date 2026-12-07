package handlers

import (
	"strings"
	"testing"
)

func TestSanitizeContent(t *testing.T) {
	bad := `<p>Halo<script>alert(1)</script></p><img src="x" onerror="alert(1)"><a href="javascript:alert(1)">klik</a><iframe src="https://situs-jahat.example/x"></iframe><p onclick="alert(1)">teks</p><svg onload="alert(1)"></svg>`
	out := sanitizeContent(bad)
	for _, s := range []string{"<script", "onerror", "javascript:", "situs-jahat", "onclick", "onload", "<svg"} {
		if strings.Contains(strings.ToLower(out), s) {
			t.Errorf("masih ada %q: %s", s, out)
		}
	}
	good := `<p>Paragraf <strong>tebal</strong> <em>miring</em> <a href="https://contoh.id" target="_blank">tautan</a> <a href="/berita/x">internal</a></p>` +
		`<h2>Judul</h2><figure style="width:60%; max-width:100%; margin: 24px auto; text-align:center;"><img src="/uploads/1.png" alt="" style="width:100%; height:auto; border-radius:8px;" /></figure>` +
		`<blockquote><p>Kutipan</p><cite>Sumber</cite></blockquote><ul><li>satu</li></ul><hr/><pre><code>kode</code></pre>` +
		`<div class="embed"><iframe src="https://www.youtube.com/embed/aqz-KE-bpKQ" allowfullscreen></iframe></div>` +
		`<table><tr><td>sel</td></tr></table><p><img class="alignnone wp-image-1" src="/uploads/wp/2026/11/a.webp" width="918" height="459"><em>keterangan</em></p>`
	out = sanitizeContent(good)
	for _, s := range []string{"<strong>tebal</strong>", `href="https://contoh.id"`, `target="_blank"`, `href="/berita/x"`, "<h2>Judul</h2>", "width: 60%", "text-align: center", `src="/uploads/1.png"`, "<cite>Sumber</cite>", "<li>satu</li>", "<hr", "<code>kode</code>", `class="embed"`, `src="https://www.youtube.com/embed/aqz-KE-bpKQ"`, "allowfullscreen", "<td>sel</td>", `class="alignnone wp-image-1"`, `width="918"`, "<em>keterangan</em>"} {
		if !strings.Contains(out, s) {
			t.Errorf("hilang %q:\n%s", s, out)
		}
	}
	t.Log(out)
}
