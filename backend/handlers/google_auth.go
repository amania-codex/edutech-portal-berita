package handlers

// Masuk dengan Google (OAuth 2.0 authorization code flow, dijalankan di server).
//
// Alur: /api/auth/google → halaman Google → /api/auth/google/callback → cookie sesi → kembali ke situs.
// Client Secret hanya ada di server. Pengaturan di backend/.env:
//   GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET
//   (opsional) GOOGLE_REDIRECT_URL — bawaan: {SITE_URL}/api/auth/google/callback,
//              atau http://localhost:{PORT}/api/auth/google/callback bila SITE_URL kosong
//   (opsional) FRONTEND_URL — tujuan setelah masuk; bawaan SITE_URL, atau http://localhost:4321

import (
	cryptorand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"news-portal-backend/database"
	"news-portal-backend/models"

	"github.com/gofiber/fiber/v2"
	"golang.org/x/crypto/bcrypt"
)

// Alamat Google; bisa diganti lewat env hanya untuk pengujian (server tiruan)
func googleAuthURL() string  { return envOr("GOOGLE_AUTH_URL", "https://accounts.google.com/o/oauth2/v2/auth") }
func googleTokenURL() string { return envOr("GOOGLE_TOKEN_URL", "https://oauth2.googleapis.com/token") }
func googleUserURL() string  { return envOr("GOOGLE_USERINFO_URL", "https://openidconnect.googleapis.com/v1/userinfo") }

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func googleEnabled() bool {
	return os.Getenv("GOOGLE_CLIENT_ID") != "" && os.Getenv("GOOGLE_CLIENT_SECRET") != ""
}

func googleRedirectURL() string {
	if v := os.Getenv("GOOGLE_REDIRECT_URL"); v != "" {
		return v
	}
	if site := strings.TrimRight(os.Getenv("SITE_URL"), "/"); site != "" {
		return site + "/api/auth/google/callback"
	}
	return fmt.Sprintf("http://localhost:%s/api/auth/google/callback", envOr("PORT", "3000"))
}

func frontendURL() string {
	if v := os.Getenv("FRONTEND_URL"); v != "" {
		return strings.TrimRight(v, "/")
	}
	if site := os.Getenv("SITE_URL"); site != "" {
		return strings.TrimRight(site, "/")
	}
	return "http://localhost:4321"
}

// safeNext: hanya jalur di situs sendiri (cegah pengalihan ke situs lain)
func safeNext(next string) string {
	if strings.HasPrefix(next, "/") && !strings.HasPrefix(next, "//") && !strings.ContainsAny(next, "\\\r\n") {
		return next
	}
	return ""
}

func setAuthCookie(c *fiber.Ctx, token string) {
	c.Cookie(&fiber.Cookie{
		Name:     "auth_token",
		Value:    token,
		Path:     "/",
		HTTPOnly: true,
		Secure:   os.Getenv("APP_ENV") == "production",
		SameSite: "Lax",
		MaxAge:   7 * 24 * 3600,
	})
}

// GoogleStatus — GET /api/auth/google/status: tombol Google ditampilkan hanya bila sudah diatur
func GoogleStatus(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{"enabled": googleEnabled()})
}

// GoogleLogin — GET /api/auth/google?next=/jalur
func GoogleLogin(c *fiber.Ctx) error {
	if !googleEnabled() {
		return c.Redirect(frontendURL()+"/login?error=google-off", fiber.StatusFound)
	}
	b := make([]byte, 16)
	if _, err := cryptorand.Read(b); err != nil {
		return c.Redirect(frontendURL()+"/login?error=google", fiber.StatusFound)
	}
	state := hex.EncodeToString(b)
	// state + tujuan disimpan di cookie singkat; dicocokkan saat Google mengembalikan pengguna
	c.Cookie(&fiber.Cookie{
		Name: "g_state", Value: state + "|" + url.QueryEscape(safeNext(c.Query("next"))), Path: "/api/auth/google",
		HTTPOnly: true, Secure: os.Getenv("APP_ENV") == "production", SameSite: "Lax", MaxAge: 600,
	})
	q := url.Values{
		"client_id":     {os.Getenv("GOOGLE_CLIENT_ID")},
		"redirect_uri":  {googleRedirectURL()},
		"response_type": {"code"},
		"scope":         {"openid email profile"},
		"state":         {state},
		"prompt":        {"select_account"},
	}
	return c.Redirect(googleAuthURL()+"?"+q.Encode(), fiber.StatusFound)
}

type googleUser struct {
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
}

var googleHTTP = &http.Client{Timeout: 10 * time.Second}

func exchangeGoogleCode(code string) (*googleUser, error) {
	res, err := googleHTTP.PostForm(googleTokenURL(), url.Values{
		"code":          {code},
		"client_id":     {os.Getenv("GOOGLE_CLIENT_ID")},
		"client_secret": {os.Getenv("GOOGLE_CLIENT_SECRET")},
		"redirect_uri":  {googleRedirectURL()},
		"grant_type":    {"authorization_code"},
	})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var tok struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err := json.Unmarshal(body, &tok); err != nil || res.StatusCode != 200 || tok.AccessToken == "" {
		return nil, fmt.Errorf("token Google ditolak (%d): %s", res.StatusCode, tok.Error)
	}
	req, _ := http.NewRequest("GET", googleUserURL(), nil)
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	ures, err := googleHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer ures.Body.Close()
	var gu googleUser
	if err := json.NewDecoder(io.LimitReader(ures.Body, 1<<20)).Decode(&gu); err != nil || ures.StatusCode != 200 || gu.Sub == "" {
		return nil, fmt.Errorf("profil Google tidak terbaca (%d)", ures.StatusCode)
	}
	return &gu, nil
}

// GoogleCallback — GET /api/auth/google/callback?code=&state=
func GoogleCallback(c *fiber.Ctx) error {
	fail := func(code string) error {
		c.Cookie(&fiber.Cookie{Name: "g_state", Value: "", Path: "/api/auth/google", MaxAge: -1})
		return c.Redirect(frontendURL()+"/login?error="+code, fiber.StatusFound)
	}
	if !googleEnabled() {
		return fail("google-off")
	}
	if c.Query("error") != "" { // pengguna membatalkan di halaman Google
		return fail("google-batal")
	}
	parts := strings.SplitN(c.Cookies("g_state"), "|", 2)
	if len(parts) != 2 || parts[0] == "" || parts[0] != c.Query("state") || c.Query("code") == "" {
		return fail("google")
	}
	next, _ := url.QueryUnescape(parts[1])
	c.Cookie(&fiber.Cookie{Name: "g_state", Value: "", Path: "/api/auth/google", MaxAge: -1})

	gu, err := exchangeGoogleCode(c.Query("code"))
	if err != nil {
		log.Println("Login Google:", err)
		return fail("google")
	}
	email := strings.ToLower(strings.TrimSpace(gu.Email))
	if !gu.EmailVerified || !validEmail(email) {
		return fail("google-email")
	}

	// Cari akun: lewat ID Google, lalu lewat email (akun lama otomatis tersambung), atau buat baru
	var user models.User
	if err := database.DB.Where("google_id = ?", gu.Sub).Limit(1).Find(&user).Error; err != nil {
		return fail("google")
	}
	if user.ID == 0 {
		database.DB.Where("email = ?", email).Limit(1).Find(&user)
	}
	if user.ID == 0 {
		var deleted int64
		database.DB.Unscoped().Model(&models.User{}).Where("email = ?", email).Count(&deleted)
		if deleted > 0 {
			return fail("google-email")
		}
		name := strings.TrimSpace(gu.Name)
		if len([]rune(name)) < 2 {
			name = strings.Split(email, "@")[0]
		}
		if r := []rune(name); len(r) > 100 {
			name = string(r[:100])
		}
		// password acak (tidak diketahui siapa pun); pengguna masuk lewat Google atau "lupa password"
		rnd := make([]byte, 24)
		cryptorand.Read(rnd)
		hash, _ := bcrypt.GenerateFromPassword([]byte(hex.EncodeToString(rnd)), 10)
		now := time.Now()
		user = models.User{Name: name, Email: email, Password: string(hash), Role: models.RoleUser, GoogleID: gu.Sub, PasswordUnset: true, LastLoginAt: &now}
		if strings.HasPrefix(gu.Picture, "https://") {
			user.Avatar = gu.Picture
		}
		if err := database.DB.Create(&user).Error; err != nil {
			log.Println("Login Google: gagal membuat akun:", err)
			return fail("google")
		}
		CreateSystemNotification(user.ID, "Selamat datang di EduTech Portal Berita! Akun Anda dibuat lewat Google.", "")
	} else {
		if user.Suspended { // akun nonaktif: tolak tanpa mencatat login
			return fail("nonaktif")
		}
		updates := map[string]interface{}{"last_login_at": time.Now()}
		if user.GoogleID == "" {
			updates["google_id"] = gu.Sub
		}
		if user.Avatar == "" && strings.HasPrefix(gu.Picture, "https://") {
			updates["avatar"] = gu.Picture
		}
		database.DB.Model(&models.User{}).Where("id = ?", user.ID).Updates(updates)
	}
	if user.Suspended {
		return fail("nonaktif")
	}

	token, err := generateToken(user)
	if err != nil {
		return fail("google")
	}
	setAuthCookie(c, token)
	if next == "" {
		next = "/user"
		if models.IsStaffRole(user.Role) {
			next = "/dashboard"
		}
	}
	return c.Redirect(frontendURL()+next, fiber.StatusFound)
}
