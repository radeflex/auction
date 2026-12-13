package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

type User struct {
	ID     int64  `json:"id"`
	Login  string `json:"login"`
	Email  string `json:"email"`
	Role   string `json:"role"`
	Status string `json:"status"`
}
type session struct {
	UserID int64  `json:"user_id"`
	CSRF   string `json:"csrf"`
}
type authKey struct{}
type authInfo struct {
	User    User
	Session session
	Token   string
	Cookie  bool
}

var loginPattern = regexp.MustCompile(`^[\p{L}\p{N}]{3,30}$`)

func validEmail(s string) bool {
	v, err := mail.ParseAddress(s)
	return err == nil && v.Address == s && len(s) <= 100 && !strings.ContainsAny(s, "\r\n")
}
func sessionKey(token string) string {
	s := sha256.Sum256([]byte(token))
	return "session:" + hex.EncodeToString(s[:])
}
func (a *App) authenticate(r *http.Request) (authInfo, error) {
	if v, ok := r.Context().Value(authKey{}).(authInfo); ok {
		return v, nil
	}
	var info authInfo
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		info.Token = strings.TrimPrefix(h, "Bearer ")
	} else if c, err := r.Cookie("auction_session"); err == nil {
		info.Token = c.Value
		info.Cookie = true
	}
	if info.Token == "" {
		return info, &APIError{401, "authentication required"}
	}
	raw, err := a.Redis.Get(r.Context(), sessionKey(info.Token)).Bytes()
	if err != nil {
		return info, &APIError{401, "session expired"}
	}
	if err = json.Unmarshal(raw, &info.Session); err != nil {
		return info, err
	}
	err = a.DB.QueryRow(r.Context(), "SELECT id,login,email,role,status FROM users WHERE id=$1", info.Session.UserID).Scan(&info.User.ID, &info.User.Login, &info.User.Email, &info.User.Role, &info.User.Status)
	if err != nil {
		return info, &APIError{401, "invalid account"}
	}
	if info.User.Status != "ACTIVE" {
		return info, forbidden()
	}
	if info.Cookie && r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" {
		if subtle.ConstantTimeCompare([]byte(info.Session.CSRF), []byte(r.Header.Get("X-CSRF-Token"))) != 1 {
			return info, &APIError{403, "invalid CSRF token"}
		}
	}
	return info, nil
}
func (a *App) user(r *http.Request) (User, error) { i, e := a.authenticate(r); return i.User, e }
func (a *App) issueSession(w http.ResponseWriter, r *http.Request, u User) error {
	token, csrf := ID(), ID()
	raw, _ := json.Marshal(session{u.ID, csrf})
	if err := a.Redis.Set(r.Context(), sessionKey(token), raw, a.Cfg.SessionTTL).Err(); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: "auction_session", Value: token, Path: "/", HttpOnly: true, Secure: a.Cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: int(a.Cfg.SessionTTL.Seconds())})
	jsonResponse(w, 200, map[string]any{"user": u, "token": token, "csrf_token": csrf, "expires_in": int(a.Cfg.SessionTTL.Seconds())})
	return nil
}
func (a *App) register(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Login    string `json:"login"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if !loginPattern.MatchString(in.Login) || !validEmail(in.Email) || len(in.Password) < 10 || len(in.Password) > 72 {
		return bad("login: 3-30 letters/digits; valid email; password: 10-72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), 12)
	if err != nil {
		return err
	}
	u := User{Login: in.Login, Email: strings.ToLower(in.Email), Role: "USER", Status: "ACTIVE"}
	err = a.DB.QueryRow(r.Context(), "INSERT INTO users(login,email,password_hash) VALUES($1,$2,$3) RETURNING id", u.Login, u.Email, string(hash)).Scan(&u.ID)
	if err != nil {
		return err
	}
	return a.issueSession(w, r, u)
}
func (a *App) login(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	var u User
	var hash string
	err := a.DB.QueryRow(r.Context(), "SELECT id,login,email,role,status,password_hash FROM users WHERE lower(login)=lower($1)", in.Login).Scan(&u.ID, &u.Login, &u.Email, &u.Role, &u.Status, &hash)
	if err != nil {
		hash = "$2a$12$R9h/cIPz0gi.URNNX3kh2OPST9/PgBkqquzi.Ss7KIUgO2t0jWMUW"
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil || err != nil || u.Status != "ACTIVE" {
		return &APIError{401, "invalid credentials"}
	}
	return a.issueSession(w, r, u)
}
func (a *App) logout(w http.ResponseWriter, r *http.Request) error {
	info, err := a.authenticate(r)
	if err != nil {
		return err
	}
	if err = a.Redis.Del(r.Context(), sessionKey(info.Token)).Err(); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: "auction_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.Cfg.CookieSecure, SameSite: http.SameSiteLaxMode})
	w.WriteHeader(204)
	return nil
}
func (a *App) me(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, u)
	return nil
}
func (a *App) updateMe(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	var in struct {
		Login           *string `json:"login"`
		Email           *string `json:"email"`
		Password        *string `json:"password"`
		CurrentPassword string  `json:"current_password"`
	}
	if err = decode(w, r, &in); err != nil {
		return err
	}
	if in.Login != nil && !loginPattern.MatchString(*in.Login) {
		return bad("invalid login")
	}
	if in.Email != nil && !validEmail(*in.Email) {
		return bad("invalid email")
	}
	var hash *string
	if in.Password != nil {
		if len(*in.Password) < 10 || len(*in.Password) > 72 {
			return bad("password: 10-72 bytes")
		}
		var current string
		if err = a.DB.QueryRow(r.Context(), "SELECT password_hash FROM users WHERE id=$1", u.ID).Scan(&current); err != nil {
			return err
		}
		if bcrypt.CompareHashAndPassword([]byte(current), []byte(in.CurrentPassword)) != nil {
			return &APIError{401, "current password required"}
		}
		b, e := bcrypt.GenerateFromPassword([]byte(*in.Password), 12)
		if e != nil {
			return e
		}
		s := string(b)
		hash = &s
	}
	err = a.DB.QueryRow(r.Context(), "UPDATE users SET login=COALESCE($2,login),email=COALESCE(lower($3),email),password_hash=COALESCE($4,password_hash) WHERE id=$1 RETURNING login,email", u.ID, in.Login, in.Email, hash).Scan(&u.Login, &u.Email)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, u)
	return nil
}
func (a *App) blockUser(w http.ResponseWriter, r *http.Request) error {
	u, err := a.user(r)
	if err != nil {
		return err
	}
	if u.Role != "ADMIN" {
		return forbidden()
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if id == u.ID {
		return bad("cannot block yourself")
	}
	var in struct {
		Status string `json:"status"`
	}
	if err = decode(w, r, &in); err != nil {
		return err
	}
	if in.Status != "ACTIVE" && in.Status != "BLOCKED" {
		return bad("invalid status")
	}
	err = a.tx(r.Context(), func(tx pgx.Tx) error {
		tag, e := tx.Exec(r.Context(), "UPDATE users SET status=$2 WHERE id=$1", id, in.Status)
		if e != nil {
			return e
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return audit(r.Context(), tx, u.ID, "USER_"+in.Status, id)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
func (a *App) BootstrapAdmin(ctx context.Context) error {
	if a.Cfg.AdminPassword == "" {
		return nil
	}
	if !loginPattern.MatchString(a.Cfg.AdminLogin) || !validEmail(a.Cfg.AdminEmail) || len(a.Cfg.AdminPassword) < 10 || len(a.Cfg.AdminPassword) > 72 {
		return bad("invalid initial admin credentials")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(a.Cfg.AdminPassword), 12)
	if err != nil {
		return err
	}
	_, err = a.DB.Exec(ctx, "INSERT INTO users(login,email,password_hash,role) VALUES($1,$2,$3,'ADMIN') ON CONFLICT DO NOTHING", a.Cfg.AdminLogin, a.Cfg.AdminEmail, string(hash))
	return err
}
func (a *App) allowedOrigin(origin string) bool {
	return origin != "" && (origin == a.Cfg.AllowedOrigin || origin == strings.TrimRight(a.Cfg.PublicURL, "/"))
}

func (a *App) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		defer func() {
			if v := recover(); v != nil {
				slog.Error("panic", "error", v)
				a.fail(w, &APIError{500, "internal server error"})
			}
			route := r.Pattern
			if route == "" {
				route = "unmatched"
			}
			a.Latency.WithLabelValues(route).Observe(time.Since(start).Seconds())
			if route != "" && !strings.HasPrefix(r.URL.Path, "/health/") && r.URL.Path != "/metrics" {
				slog.Info("HTTP request completed", "method", r.Method, "route", route, "duration_ms", time.Since(start).Milliseconds())
			}
		}()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Cache-Control", "no-store")
		if origin := r.Header.Get("Origin"); origin != "" {
			if !a.allowedOrigin(origin) {
				a.fail(w, forbidden())
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-CSRF-Token")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		}
		if r.Method == "OPTIONS" {
			w.WriteHeader(204)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/payments/webhook" {
			ip := r.RemoteAddr
			if host, _, err := net.SplitHostPort(ip); err == nil {
				ip = host
			}
			if a.Cfg.TrustProxy && net.ParseIP(r.Header.Get("X-Real-IP")) != nil {
				ip = r.Header.Get("X-Real-IP")
			}
			key := "rate:" + ip + ":" + time.Now().UTC().Format("200601021504")
			limit := int64(600)
			if strings.HasPrefix(r.URL.Path, "/api/auth/") {
				key = "auth:" + key
				limit = 30
			}
			n, err := a.Redis.Eval(r.Context(), `local n=redis.call('INCR',KEYS[1]); if n==1 then redis.call('EXPIRE',KEYS[1],65) end; return n`, []string{key}).Int64()
			if err != nil {
				a.fail(w, &APIError{503, "rate limiter unavailable"})
				return
			}
			if n > limit {
				w.Header().Set("Retry-After", "60")
				a.fail(w, &APIError{429, "too many requests"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
func textValid(s string, min, max int) bool {
	n := utf8.RuneCountInString(strings.TrimSpace(s))
	return n >= min && n <= max
}
