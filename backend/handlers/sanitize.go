package handlers

import (
	"regexp"

	"github.com/microcosm-cc/bluemonday"
)

// Isi berita ditulis banyak orang (penulis, kontributor). Sebelum disimpan, HTML-nya
// dibersihkan: format dari editor (paragraf, judul, gambar, kutipan, daftar, tabel, embed)
// tetap ada, tetapi <script>, atribut on*, tautan javascript:, dan iframe dari situs
// yang tidak dikenal dibuang. Tanpa ini, tulisan bisa menjalankan kode di browser editor/admin
// saat ditinjau, lalu di browser pembaca setelah terbit.
var contentPolicy = newContentPolicy()

// Embed yang boleh: video & peta dari layanan umum
var embedSrc = regexp.MustCompile(`^https://(www\.)?(youtube\.com|youtube-nocookie\.com|player\.vimeo\.com|google\.com/maps|maps\.google\.com|open\.spotify\.com|docs\.google\.com|drive\.google\.com|facebook\.com/plugins|instagram\.com|tiktok\.com/embed)/`)

func newContentPolicy() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.RequireNoFollowOnLinks(false)
	p.AllowRelativeURLs(true)
	p.AllowURLSchemes("http", "https", "mailto", "tel")

	p.AllowElements("figure", "figcaption", "cite", "mark", "s", "u", "sub", "sup", "hr", "div", "span", "section", "small")
	// class aman (tidak bisa menjalankan kode); dipakai embed & arsip WordPress (alignnone, wp-image-...)
	p.AllowAttrs("class").Globally()
	p.AllowAttrs("target").Matching(regexp.MustCompile(`^_blank$`)).OnElements("a")
	p.AllowAttrs("width", "height").Matching(bluemonday.NumberOrPercent).OnElements("img", "iframe", "table", "td", "th")
	// gaya tata letak gambar dari editor (lebar, rata kiri/kanan/tengah), nilainya diperiksa bluemonday
	p.AllowStyles("width", "max-width", "height", "margin", "text-align", "border-radius").OnElements("figure", "img", "p", "div", "td", "th", "span")

	p.AllowElements("iframe")
	p.AllowAttrs("src").Matching(embedSrc).OnElements("iframe")
	p.AllowAttrs("allowfullscreen", "frameborder", "title", "loading", "referrerpolicy").OnElements("iframe")
	p.AllowAttrs("allow").Matching(regexp.MustCompile(`^[a-z\-; ]*$`)).OnElements("iframe")
	return p
}

// sanitizeContent membersihkan HTML isi berita sebelum disimpan.
func sanitizeContent(html string) string {
	return contentPolicy.Sanitize(html)
}
