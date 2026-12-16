package handlers

import (
	"bytes"
	"errors"
	"html/template"
	"log"
	"net/textproto"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"news-portal-backend/database"
	"news-portal-backend/models"

	"gorm.io/gorm"
)

// Pengirim newsletter (goroutine dari main):
//  1. email konfirmasi untuk pendaftar baru,
//  2. edisi pertama segera setelah dikonfirmasi,
//  3. ringkasan berita setiap pagi pukul NEWSLETTER_JAM (WIB, bawaan 6).
//
// Semua keadaan tersimpan di tabel pelanggan, jadi aman bila backend dinyalakan ulang di tengah pengiriman.

const (
	editionFormat  = "2006-01-02"
	editionWindow  = 6 * time.Hour // terlambat lebih dari ini: edisi hari itu dilewati
	editionSize    = 6
	maxMailFails   = 5
	pendingMaxAge  = 30 * 24 * time.Hour
	mailGap        = 300 * time.Millisecond
	mailBatch      = 50
	outageCooldown = 10 * time.Minute
)

var (
	newsletterWake  = make(chan struct{}, 1)
	newsletterErrMu sync.Mutex
	newsletterErr   string
)

func wakeNewsletter() {
	select {
	case newsletterWake <- struct{}{}:
	default:
	}
}

func setNewsletterError(s string) {
	newsletterErrMu.Lock()
	newsletterErr = s
	newsletterErrMu.Unlock()
}

func newsletterLastError() string {
	newsletterErrMu.Lock()
	defer newsletterErrMu.Unlock()
	return newsletterErr
}

func newsletterHour() int {
	if h, err := strconv.Atoi(strings.TrimSpace(os.Getenv("NEWSLETTER_JAM"))); err == nil && h >= 0 && h <= 23 {
		return h
	}
	return 6
}

// morningEdition — tanggal edisi yang sedang waktunya dikirim (kosong = di luar jam kirim).
func morningEdition(now time.Time, hour int) string {
	now = now.In(wib)
	start := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, wib)
	if now.Before(start) || now.Sub(start) >= editionWindow {
		return ""
	}
	return now.Format(editionFormat)
}

// mailErrorHint — alasan gagal dalam bahasa yang bisa ditindaklanjuti.
func mailErrorHint(err error) string {
	var reply *textproto.Error
	if errors.As(err, &reply) && (reply.Code == 534 || reply.Code == 535) {
		return "nama pengguna atau sandi SMTP ditolak. Untuk Gmail, pakai Sandi Aplikasi 16 huruf, bukan sandi akun biasa."
	}
	return truncate(err.Error(), 300)
}

// editionArticles — berita 24 jam terakhir, yang paling banyak dibaca lebih dulu.
// recent: bila kurang dari tiga, pakai yang terbaru (untuk edisi pertama & email uji).
func editionArticles(now time.Time, recent bool) []models.Article {
	var list []models.Article
	base := func() *gorm.DB {
		return database.DB.Select("id", "title", "slug", "excerpt", "image_url", "category", "created_at").Where("is_published = ?", true)
	}
	base().Where("created_at >= ? AND created_at <= ?", now.Add(-24*time.Hour), now).Order("view_count desc, id desc").Limit(editionSize).Find(&list)
	if recent && len(list) < 3 {
		list = nil
		base().Order("created_at desc, id desc").Limit(editionSize).Find(&list)
	}
	return list
}

func newsletterLink(action, token string) string {
	return frontendURL() + "/newsletter/" + action + "?token=" + token
}

type mailItem struct{ Title, Category, Excerpt, URL, Image string }

type mailView struct {
	Site, Title, Intro, Button, ButtonURL, Note, Unsubscribe string
	Items                                                    []mailItem
}

// Tabel dan gaya sebaris: satu-satunya tata letak yang konsisten di Gmail, Outlook, dan Apple Mail.
var mailTemplate = template.Must(template.New("email").Parse(`<!doctype html>
<html lang="id"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Title}}</title></head>
<body style="margin:0;padding:0;background:#eef2f6;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" bgcolor="#eef2f6"><tr><td align="center" style="padding:24px 12px;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" bgcolor="#ffffff" style="max-width:600px;font-family:Arial,Helvetica,sans-serif;color:#1e293b;">
<tr><td bgcolor="#0e1e33" style="padding:18px 28px;"><a href="{{.Site}}"><img src="{{.Site}}/logo/email.png?v=2" width="220" height="51" alt="EduTechID.com" style="display:block;border:0;color:#ffffff;font-size:20px;font-weight:bold;"></a></td></tr>
<tr><td style="padding:28px 28px 8px;">
<h1 style="margin:0 0 10px;font-size:22px;line-height:1.3;color:#0e1e33;">{{.Title}}</h1>
<p style="margin:0;font-size:15px;line-height:1.6;color:#475569;">{{.Intro}}</p></td></tr>
{{range .Items}}<tr><td style="padding:20px 28px 0;">
{{if .Image}}<a href="{{.URL}}"><img src="{{.Image}}" width="544" alt="" style="display:block;width:100%;height:auto;border:0;margin-bottom:12px;"></a>{{end}}
{{if .Category}}<p style="margin:0 0 4px;font-size:12px;font-weight:bold;color:#0f766e;">{{.Category}}</p>{{end}}
<a href="{{.URL}}" style="font-size:17px;line-height:1.4;font-weight:bold;color:#0e1e33;text-decoration:none;">{{.Title}}</a>
{{if .Excerpt}}<p style="margin:6px 0 0;font-size:14px;line-height:1.6;color:#475569;">{{.Excerpt}}</p>{{end}}</td></tr>{{end}}
<tr><td style="padding:24px 28px 28px;"><table role="presentation" cellpadding="0" cellspacing="0"><tr><td bgcolor="#1d4f91" style="border-radius:6px;"><a href="{{.ButtonURL}}" style="display:inline-block;padding:12px 22px;font-size:15px;font-weight:bold;color:#ffffff;text-decoration:none;">{{.Button}}</a></td></tr></table></td></tr>
<tr><td style="padding:18px 28px;border-top:1px solid #e2e8f0;font-size:12px;line-height:1.6;color:#64748b;">{{.Note}}{{if .Unsubscribe}} <a href="{{.Unsubscribe}}" style="color:#64748b;">Berhenti berlangganan</a>{{end}}</td></tr>
</table></td></tr></table></body></html>`))

func renderMail(v mailView) (html, text string, err error) {
	v.Site = frontendURL()
	var h bytes.Buffer
	if err := mailTemplate.Execute(&h, v); err != nil {
		return "", "", err
	}
	var t strings.Builder
	t.WriteString(v.Title + "\n\n" + v.Intro + "\n\n")
	for _, i := range v.Items {
		t.WriteString("- " + i.Title + "\n  " + i.URL + "\n\n")
	}
	t.WriteString(v.Button + ":\n" + v.ButtonURL + "\n\n" + v.Note)
	if v.Unsubscribe != "" {
		t.WriteString("\nBerhenti berlangganan: " + v.Unsubscribe)
	}
	return h.String(), t.String() + "\n", nil
}

func confirmMail(s models.NewsletterSubscriber) (mailMessage, error) {
	html, text, err := renderMail(mailView{
		Title:  "Konfirmasi langganan newsletter",
		Intro:  "Alamat email ini didaftarkan untuk menerima ringkasan berita pendidikan dan teknologi dari EduTechID.com setiap pagi. Tekan tombol di bawah untuk mengaktifkannya.",
		Button: "Ya, aktifkan langganan", ButtonURL: newsletterLink("konfirmasi", s.Token),
		Note: "Tidak merasa mendaftar? Abaikan saja email ini, Anda tidak akan menerima newsletter.",
	})
	return mailMessage{To: s.Email, Subject: "Konfirmasi langganan newsletter EduTechID.com", HTML: html, Text: text}, err
}

var bulan = [...]string{"", "Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}

func editionMail(s models.NewsletterSubscriber, articles []models.Article, now time.Time) (mailMessage, error) {
	site := frontendURL()
	now = now.In(wib)
	v := mailView{
		Title:  "Berita pilihan, " + strconv.Itoa(now.Day()) + " " + bulan[now.Month()] + " " + strconv.Itoa(now.Year()),
		Intro:  "Ringkasan berita pendidikan dan teknologi untuk Anda.",
		Button: "Baca berita lainnya", ButtonURL: site,
		Note: "Anda menerima email ini karena berlangganan newsletter EduTechID.com.",
	}
	for i, a := range articles {
		item := mailItem{Title: oneLine(a.Title), Category: a.Category, Excerpt: truncateRunes(oneLine(a.Excerpt), 180), URL: site + "/berita/" + a.Slug}
		if i == 0 { // satu foto saja agar email ringan
			if strings.HasPrefix(a.ImageURL, "/uploads/") {
				item.Image = site + a.ImageURL
			} else if strings.HasPrefix(a.ImageURL, "https://") {
				item.Image = a.ImageURL
			}
		}
		v.Items = append(v.Items, item)
	}
	m := mailMessage{To: s.Email, Subject: oneLine(articles[0].Title)}
	if s.Token != "" {
		v.Unsubscribe = newsletterLink("berhenti", s.Token)
		m.Unsubscribe = site + "/api/newsletter/berhenti?token=" + s.Token
	}
	var err error
	m.HTML, m.Text, err = renderMail(v)
	return m, err
}

// mailJob — satu email yang harus dikirim dan kolom yang diubah setelah berhasil.
type mailJob struct {
	sub  models.NewsletterSubscriber
	mail mailMessage
	done map[string]interface{}
}

// newsletterJobs mengumpulkan email yang perlu dikirim saat ini.
func newsletterJobs(now time.Time) []mailJob {
	due := func() *gorm.DB {
		return database.DB.Where("fail_count < ? AND (retry_at IS NULL OR retry_at <= ?)", maxMailFails, now).Order("id").Limit(mailBatch)
	}
	var jobs []mailJob
	add := func(s models.NewsletterSubscriber, m mailMessage, err error, done map[string]interface{}) {
		if err != nil {
			log.Println("Newsletter: gagal menyusun email:", err)
			return
		}
		jobs = append(jobs, mailJob{s, m, done})
	}

	var pending []models.NewsletterSubscriber
	due().Where("confirmed_at IS NULL AND confirm_sent_at IS NULL").Find(&pending)
	for _, s := range pending {
		if s.Token == "" { // pendaftar dari sebelum email diaktifkan
			s.Token = randomHex(24)
			if database.DB.Model(&models.NewsletterSubscriber{}).Where("id = ?", s.ID).Update("token", s.Token).Error != nil {
				continue
			}
		}
		m, err := confirmMail(s)
		add(s, m, err, map[string]interface{}{"confirm_sent_at": now, "confirm_count": s.ConfirmCount + 1})
	}

	today := now.In(wib).Format(editionFormat)
	var fresh []models.NewsletterSubscriber
	due().Where("confirmed_at IS NOT NULL AND last_edition = ''").Find(&fresh)
	if len(fresh) > 0 {
		if articles := editionArticles(now, true); len(articles) > 0 {
			for _, s := range fresh {
				m, err := editionMail(s, articles, now)
				add(s, m, err, map[string]interface{}{"last_edition": today, "last_sent_at": now})
			}
		}
	}

	if edition := morningEdition(now, newsletterHour()); edition != "" {
		var readers []models.NewsletterSubscriber
		due().Where("confirmed_at IS NOT NULL AND last_edition <> '' AND last_edition < ?", edition).Find(&readers)
		if len(readers) > 0 {
			// Isi edisi dihitung dari jam kirim, jadi sama untuk semua penerima
			n := now.In(wib)
			cut := time.Date(n.Year(), n.Month(), n.Day(), newsletterHour(), 0, 0, 0, wib)
			if articles := editionArticles(cut, false); len(articles) > 0 {
				for _, s := range readers {
					m, err := editionMail(s, articles, now)
					add(s, m, err, map[string]interface{}{"last_edition": edition, "last_sent_at": now})
				}
			}
		}
	}
	return jobs
}

// sendNewsletterJobs mengirim lewat satu koneksi. Galat selain alamat ditolak menghentikan putaran ini.
func sendNewsletterJobs(jobs []mailJob) (sent int, err error) {
	session, err := openMail(loadMailConfig())
	if err != nil {
		return 0, err
	}
	defer session.close()
	for _, j := range jobs {
		row := database.DB.Model(&models.NewsletterSubscriber{}).Where("id = ?", j.sub.ID)
		if err := session.send(j.mail); err != nil {
			row.Updates(map[string]interface{}{"fail_count": j.sub.FailCount + 1, "retry_at": time.Now().Add(30 * time.Minute)})
			var rejected rejectedError
			if errors.As(err, &rejected) {
				continue
			}
			return sent, err
		}
		j.done["fail_count"], j.done["retry_at"] = 0, nil
		if err := row.Updates(j.done).Error; err != nil {
			return sent, err // tanpa catatan terkirim, melanjutkan berarti berisiko mengirim dobel
		}
		sent++
		time.Sleep(mailGap)
	}
	return sent, nil
}

func newsletterRound() (wait time.Duration) {
	wait = 30 * time.Second
	defer func() {
		if r := recover(); r != nil {
			log.Println("Newsletter: galat tak terduga:", r)
			wait = outageCooldown
		}
	}()
	if !mailConfigured() {
		return wait
	}
	jobs := newsletterJobs(time.Now())
	if len(jobs) == 0 {
		return wait
	}
	sent, err := sendNewsletterJobs(jobs)
	if sent > 0 {
		log.Printf("Newsletter: %d email terkirim", sent)
	}
	if err != nil {
		setNewsletterError(mailErrorHint(err))
		log.Println("Newsletter: pengiriman berhenti sementara:", err)
		return outageCooldown
	}
	setNewsletterError("")
	return 0 // mungkin masih ada antrean berikutnya
}

// RunNewsletter — dijalankan sebagai goroutine dari main.
func RunNewsletter() {
	var purged time.Time
	for {
		// Alamat yang tidak pernah dikonfirmasi tidak perlu disimpan terus
		if mailConfigured() && time.Since(purged) > time.Hour {
			database.DB.Where("confirmed_at IS NULL AND confirm_sent_at < ?", time.Now().Add(-pendingMaxAge)).Delete(&models.NewsletterSubscriber{})
			purged = time.Now()
		}
		wait := newsletterRound()
		if wait == outageCooldown { // server email bermasalah: jangan dicoba terus oleh tiap pendaftar baru
			time.Sleep(wait)
			continue
		}
		select {
		case <-newsletterWake:
		case <-time.After(wait):
		}
	}
}
