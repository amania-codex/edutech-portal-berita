package handlers

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"strings"
	"time"
)

// Pengiriman email lewat SMTP. Diatur di backend/.env:
//
//	SMTP_HOST, SMTP_PORT (587 = STARTTLS, 465 = TLS langsung), SMTP_USER, SMTP_PASSWORD
//	MAIL_FROM  (opsional) alamat pengirim, bawaan SMTP_USER
//	MAIL_NAME  (opsional) nama pengirim, bawaan EduTechID.com
//
// SMTP_HOST kosong = email tidak dikirim.

type mailConfig struct {
	Host, Port, User, Password, From, Name string
}

func loadMailConfig() mailConfig {
	c := mailConfig{
		Host: strings.TrimSpace(os.Getenv("SMTP_HOST")), Port: envOr("SMTP_PORT", "587"),
		User: strings.TrimSpace(os.Getenv("SMTP_USER")), Password: os.Getenv("SMTP_PASSWORD"),
		Name: envOr("MAIL_NAME", "EduTechID.com"),
	}
	c.From = strings.TrimSpace(envOr("MAIL_FROM", c.User))
	// Sandi aplikasi Google ditampilkan berspasi ("abcd efgh ijkl mnop"); spasinya bukan bagian sandi
	if strings.HasSuffix(c.Host, ".gmail.com") {
		c.Password = strings.ReplaceAll(c.Password, " ", "")
	}
	return c
}

func (c mailConfig) ready() bool { return c.Host != "" && c.From != "" }

func mailConfigured() bool { return loadMailConfig().ready() }

type mailMessage struct {
	To, Subject, HTML, Text string
	Unsubscribe             string // alamat berhenti berlangganan sekali klik (opsional)
}

// rejectedError — alamat penerima ditolak permanen (bukan gangguan server email).
type rejectedError struct{ err error }

func (e rejectedError) Error() string { return e.err.Error() }

// oneLine mencegah judul berisi baris baru menyisipkan header email lain.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// buildMessage menyusun email teks + HTML sesuai MIME.
func buildMessage(c mailConfig, m mailMessage, now time.Time) ([]byte, error) {
	var body bytes.Buffer
	parts := multipart.NewWriter(&body)
	for _, p := range []struct{ kind, text string }{{"text/plain", m.Text}, {"text/html", m.HTML}} {
		w, err := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {p.kind + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		q := quotedprintable.NewWriter(w)
		if _, err := q.Write([]byte(p.text)); err != nil {
			return nil, err
		}
		if err := q.Close(); err != nil {
			return nil, err
		}
	}
	if err := parts.Close(); err != nil {
		return nil, err
	}
	domain := c.From[strings.LastIndex(c.From, "@")+1:]
	var out bytes.Buffer
	header := func(k, v string) { fmt.Fprintf(&out, "%s: %s\r\n", k, v) }
	header("From", (&mail.Address{Name: oneLine(c.Name), Address: c.From}).String())
	header("To", (&mail.Address{Address: m.To}).String())
	header("Subject", mime.QEncoding.Encode("utf-8", oneLine(m.Subject)))
	header("Date", now.Format(time.RFC1123Z))
	header("Message-ID", "<"+randomHex(16)+"@"+domain+">")
	if m.Unsubscribe != "" {
		header("List-Unsubscribe", "<"+m.Unsubscribe+">")
		header("List-Unsubscribe-Post", "List-Unsubscribe=One-Click")
	}
	header("MIME-Version", "1.0")
	header("Content-Type", `multipart/alternative; boundary="`+parts.Boundary()+`"`)
	out.WriteString("\r\n")
	out.Write(body.Bytes())
	return out.Bytes(), nil
}

// mailSession — satu koneksi SMTP untuk beberapa email.
type mailSession struct {
	conf   mailConfig
	conn   net.Conn
	client *smtp.Client
}

func openMail(c mailConfig) (*mailSession, error) {
	if !c.ready() {
		return nil, errors.New("SMTP belum diatur di backend/.env")
	}
	addr := net.JoinHostPort(c.Host, c.Port)
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	tlsConf := &tls.Config{ServerName: c.Host}
	var conn net.Conn
	var err error
	if c.Port == "465" {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsConf)
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		conn.Close()
		return nil, err
	}
	s := &mailSession{conf: c, conn: conn, client: client}
	if err := s.login(tlsConf); err != nil {
		client.Close()
		return nil, err
	}
	return s, nil
}

func (s *mailSession) login(tlsConf *tls.Config) error {
	if ok, _ := s.client.Extension("STARTTLS"); ok {
		if err := s.client.StartTLS(tlsConf); err != nil {
			return err
		}
	}
	if s.conf.User == "" {
		return nil
	}
	// PlainAuth menolak mengirim sandi bila koneksi tidak terenkripsi (kecuali localhost)
	return s.client.Auth(smtp.PlainAuth("", s.conf.User, s.conf.Password, s.conf.Host))
}

func (s *mailSession) send(m mailMessage) error {
	_ = s.conn.SetDeadline(time.Now().Add(60 * time.Second))
	raw, err := buildMessage(s.conf, m, time.Now())
	if err != nil {
		return err
	}
	if err := s.client.Mail(s.conf.From); err != nil {
		return err
	}
	if err := s.client.Rcpt(m.To); err != nil {
		var reply *textproto.Error
		// 550/551/553 = alamat tidak ada; 5.4.5 & 5.7.x = kuota/kebijakan pengirim, bukan salah alamatnya
		if errors.As(err, &reply) && (reply.Code == 550 || reply.Code == 551 || reply.Code == 553) &&
			!strings.HasPrefix(reply.Msg, "5.4.") && !strings.HasPrefix(reply.Msg, "5.7.") {
			_ = s.client.Reset()
			return rejectedError{err}
		}
		return err
	}
	w, err := s.client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(raw); err != nil {
		return err
	}
	return w.Close()
}

func (s *mailSession) close() {
	_ = s.conn.SetDeadline(time.Now().Add(5 * time.Second))
	if s.client.Quit() != nil {
		s.client.Close()
	}
}

// sendMail mengirim satu email.
func sendMail(m mailMessage) error {
	s, err := openMail(loadMailConfig())
	if err != nil {
		return err
	}
	defer s.close()
	return s.send(m)
}
