package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"time"

	"auction/api"
	"auction/internal/config"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
)

type App struct {
	Cfg      config.Config
	DB       *pgxpool.Pool
	Redis    *redis.Client
	S3       *minio.Client
	HTTP     *http.Client
	Registry *prometheus.Registry
	Latency  *prometheus.HistogramVec
}
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string   { return e.Message }
func bad(message string) error      { return &APIError{400, message} }
func conflict(message string) error { return &APIError{409, message} }
func forbidden() error              { return &APIError{403, "access denied"} }
func New(ctx context.Context, c config.Config) (*App, error) {
	db, err := pgxpool.New(ctx, c.DatabaseURL)
	if err != nil {
		return nil, err
	}
	if err = db.Ping(ctx); err != nil {
		db.Close()
		return nil, err
	}
	ro, err := redis.ParseURL(c.RedisURL)
	if err != nil {
		db.Close()
		return nil, err
	}
	r := redis.NewClient(ro)
	if err = r.Ping(ctx).Err(); err != nil {
		db.Close()
		r.Close()
		return nil, err
	}
	s, err := minio.New(c.MinioEndpoint, &minio.Options{Creds: credentials.NewStaticV4(c.MinioAccess, c.MinioSecret, ""), Secure: c.MinioTLS})
	if err != nil {
		db.Close()
		r.Close()
		return nil, err
	}
	a := &App{Cfg: c, DB: db, Redis: r, S3: s, HTTP: &http.Client{Timeout: 10 * time.Second}, Registry: prometheus.NewRegistry()}
	a.Latency = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "auction_http_request_seconds", Help: "HTTP latency by matched route", Buckets: []float64{.01, .025, .05, .1, .2, .5, 1, 2, 5}}, []string{"route"})
	a.Registry.MustRegister(a.Latency, prometheus.NewGoCollector(), prometheus.NewProcessCollector(prometheus.ProcessCollectorOpts{}))
	return a, nil
}
func (a *App) Close() { a.DB.Close(); _ = a.Redis.Close() }
func ID() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func jsonResponse(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func decode(w http.ResponseWriter, r *http.Request, dst any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return &APIError{415, "Content-Type must be application/json"}
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return bad("invalid JSON: " + err.Error())
	}
	var extra any
	if err := d.Decode(&extra); err == nil {
		return bad("only one JSON object is allowed")
	} else if !errors.Is(err, io.EOF) {
		return bad("invalid trailing JSON")
	}
	return nil
}
func pathID(r *http.Request, key string) (int64, error) {
	v, err := strconv.ParseInt(r.PathValue(key), 10, 64)
	if err != nil || v <= 0 {
		return 0, bad("invalid " + key)
	}
	return v, nil
}
func (a *App) fail(w http.ResponseWriter, err error) {
	status := 500
	msg := "internal server error"
	var api *APIError
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &api):
		status, msg = api.Status, api.Message
	case errors.Is(err, pgx.ErrNoRows):
		status, msg = 404, "resource not found"
	case errors.As(err, &pg):
		switch pg.Code {
		case "23505":
			status, msg = 409, "resource already exists"
		case "23503", "23514", "22001":
			status, msg = 400, "invalid resource reference or value"
		}
	}
	if status == 500 {
		slog.Error("request failed", "error", err)
	}
	jsonResponse(w, status, map[string]any{"error": map[string]any{"code": status, "message": msg}})
}

type handler func(http.ResponseWriter, *http.Request) error

func (a *App) wrap(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			a.fail(w, err)
		}
	}
}
func (a *App) tx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SET LOCAL lock_timeout='5s'"); err != nil {
		return err
	}
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func audit(ctx context.Context, tx pgx.Tx, user any, action string, id any) error {
	_, err := tx.Exec(ctx, "INSERT INTO audit_log(actor_id,action,entity_id) VALUES($1,$2,$3)", user, action, fmt.Sprint(id))
	return err
}
func emit(ctx context.Context, tx pgx.Tx, kind string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO outbox(kind,payload) VALUES($1,$2)", kind, data)
	return err
}

// jsonRows returns DB projection names, with no ORM and no untrusted SQL interpolation.
func (a *App) jsonRows(ctx context.Context, query string, args ...any) ([]json.RawMessage, error) {
	rows, err := a.DB.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]json.RawMessage, 0)
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		out = append(out, json.RawMessage(raw))
	}
	return out, rows.Err()
}
func page(r *http.Request) (int, int) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 || limit > 100 {
		limit = 50
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}
func (a *App) Routes() http.Handler {
	m := http.NewServeMux()
	m.Handle("GET /swagger/", http.StripPrefix("/swagger/", api.SwaggerHandler()))
	m.HandleFunc("GET /docs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/swagger/", http.StatusTemporaryRedirect)
	})
	m.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(api.OpenAPI)
	})
	m.HandleFunc("GET /health/live", func(w http.ResponseWriter, r *http.Request) { jsonResponse(w, 200, map[string]string{"status": "ok"}) })
	m.HandleFunc("GET /health/ready", a.wrap(a.ready))
	m.Handle("GET /metrics", promhttp.HandlerFor(a.Registry, promhttp.HandlerOpts{}))
	m.HandleFunc("POST /api/auth/register", a.wrap(a.register))
	m.HandleFunc("POST /api/auth/login", a.wrap(a.login))
	m.HandleFunc("POST /api/auth/logout", a.wrap(a.logout))
	m.HandleFunc("GET /api/users/me", a.wrap(a.me))
	m.HandleFunc("PATCH /api/users/me", a.wrap(a.updateMe))
	m.HandleFunc("PATCH /api/admin/users/{id}", a.wrap(a.blockUser))
	m.HandleFunc("GET /api/topics", a.wrap(a.topics))
	m.HandleFunc("POST /api/topics", a.wrap(a.createTopic))
	m.HandleFunc("GET /api/lots", a.wrap(a.lots))
	m.HandleFunc("POST /api/lots", a.wrap(a.createLot))
	m.HandleFunc("GET /api/lots/{id}", a.wrap(a.lot))
	m.HandleFunc("PATCH /api/lots/{id}", a.wrap(a.updateLot))
	m.HandleFunc("GET /api/users/me/lots", a.wrap(a.myLots))
	m.HandleFunc("POST /api/lots/{id}/photos", a.wrap(a.uploadPhoto))
	m.HandleFunc("PUT /api/lots/{id}/photos/{photoId}", a.wrap(a.uploadPhoto))
	m.HandleFunc("DELETE /api/lots/{id}/photos/{photoId}", a.wrap(a.deletePhoto))
	m.HandleFunc("GET /api/photos/{id}", a.wrap(a.photo))
	m.HandleFunc("POST /api/lots/{id}/auctions", a.wrap(a.createAuction))
	m.HandleFunc("GET /api/auctions/{id}", a.wrap(a.auction))
	m.HandleFunc("POST /api/subscriptions/topics/{id}", a.wrap(a.topicSubscription))
	m.HandleFunc("DELETE /api/subscriptions/topics/{id}", a.wrap(a.topicSubscription))
	m.HandleFunc("POST /api/subscriptions/lots/{id}", a.wrap(a.lotSubscription))
	m.HandleFunc("GET /api/subscriptions", a.wrap(a.subscriptions))
	m.HandleFunc("GET /api/notifications", a.wrap(a.notifications))
	m.HandleFunc("PATCH /api/notifications/{id}", a.wrap(a.readNotification))
	m.HandleFunc("POST /api/auctions/{id}/participations", a.wrap(a.participate))
	m.HandleFunc("POST /api/auctions/{id}/bids", a.wrap(a.bid))
	m.HandleFunc("PUT /api/auctions/{id}/autobid", a.wrap(a.autobid))
	m.HandleFunc("GET /api/auctions/{id}/autobid", a.wrap(a.myAutobid))
	m.HandleFunc("GET /api/users/me/deposits", a.wrap(a.deposits))
	m.HandleFunc("GET /api/users/me/deals", a.wrap(a.myDeals))
	m.HandleFunc("GET /api/deals/{id}", a.wrap(a.deal))
	m.HandleFunc("POST /api/deals/{id}/payment", a.wrap(a.dealPayment))
	m.HandleFunc("PUT /api/deals/{id}/address", a.wrap(a.address))
	m.HandleFunc("PATCH /api/deals/{id}/shipment", a.wrap(a.shipment))
	m.HandleFunc("POST /api/deals/{id}/close", a.wrap(a.closeDeal))
	m.HandleFunc("POST /api/payments/webhook", a.wrap(a.webhook))
	m.HandleFunc("POST /api/dev/payments/{id}/confirm", a.wrap(a.mockConfirm))
	m.HandleFunc("GET /ws/auctions/{id}", a.wrap(a.auctionSocket))
	m.HandleFunc("GET /ws/notifications", a.wrap(a.notificationSocket))
	return a.middleware(m)
}
func (a *App) ready(w http.ResponseWriter, r *http.Request) error {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := a.DB.Ping(ctx); err != nil {
		return &APIError{503, "database unavailable"}
	}
	if err := a.Redis.Ping(ctx).Err(); err != nil {
		return &APIError{503, "redis unavailable"}
	}
	jsonResponse(w, 200, map[string]string{"status": "ready"})
	return nil
}
