//go:build integration

package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"auction/internal/config"
	"github.com/alicebob/miniredis/v2"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Every test owns a randomly named schema. Existing tables are never modified.
func testApp(t *testing.T) *App {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	schema := "auction_test_" + ID()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	pc, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	pc.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := filepath.Glob("../../db/migrations/V*.sql")
	if err != nil || len(migrations) == 0 {
		t.Fatal("no migrations")
	}
	for _, file := range migrations {
		sql, e := os.ReadFile(file)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = db.Exec(ctx, string(sql)); e != nil {
			t.Fatalf("migration %s: %v", file, e)
		}
	}
	rd := miniredis.RunT(t)
	cfg := config.Config{DatabaseURL: url, RedisURL: "redis://" + rd.Addr(), MinioEndpoint: "localhost:9000", MinioBucket: "lots", MinioAccess: "test", MinioSecret: "test-secret", SessionTTL: time.Hour, PaymentTTL: 48 * time.Hour, PaymentMode: "mock", WebhookSecret: strings.Repeat("w", 32), PublicURL: "http://localhost:8080", AllowedOrigin: "http://localhost:8080"}
	a, err := New(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	a.DB.Close()
	a.DB = db
	t.Cleanup(func() { a.Close(); _, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); admin.Close() })
	return a
}

func TestIntegrationPhotosAndNotifications(t *testing.T) {
	a := testApp(t)
	_, seller := registerTestUser(t, a, "seller")
	_, buyer := registerTestUser(t, a, "buyer")
	lot := request(t, a, "POST", "/api/lots", seller, map[string]any{"topic_id": 1, "title": "Чаша", "description": "Фотографии"}, 201)
	lotID := int64(lot["id"].(float64))
	objects := map[string][]byte{}
	var mu sync.Mutex
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Query().Has("location") {
			w.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(w, `<LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/"></LocationConstraint>`)
			return
		}
		switch r.Method {
		case "PUT":
			data, _ := io.ReadAll(r.Body)
			objects[r.URL.Path] = data
			w.Header().Set("ETag", `"abcdef"`)
			w.WriteHeader(200)
		case "HEAD", "GET":
			data, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(404)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
			w.Header().Set("ETag", `"abcdef"`)
			if r.Method == "GET" {
				_, _ = w.Write(data)
			}
		default:
			w.WriteHeader(204)
		}
	}))
	defer s3.Close()
	var err error
	a.S3, err = minio.New(strings.TrimPrefix(s3.URL, "http://"), &minio.Options{Creds: credentials.NewStaticV4("test", "test-secret", ""), Secure: false})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		f, _ := form.CreateFormFile("file", "image.png")
		_, _ = f.Write(append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...))
		_ = form.Close()
		r := httptest.NewRequest("POST", fmt.Sprintf("/api/lots/%d/photos", lotID), &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		r.Header.Set("Authorization", "Bearer "+seller)
		w := httptest.NewRecorder()
		a.Routes().ServeHTTP(w, r)
		if w.Code != 201 {
			t.Fatalf("photo upload: %d %s", w.Code, w.Body.String())
		}
	}
	if count(t, a, "SELECT count(*) FROM photos WHERE is_main") != 1 {
		t.Fatal("main image invariant failed")
	}
	main := count(t, a, "SELECT id FROM photos WHERE is_main")
	request(t, a, "DELETE", fmt.Sprintf("/api/lots/%d/photos/%d", lotID, main), seller, nil, 204)
	if count(t, a, "SELECT count(*) FROM photos WHERE is_main") != 1 {
		t.Fatal("deleting main image did not promote another")
	}
	request(t, a, "POST", "/api/subscriptions/topics/1", buyer, nil, 204)
	auction := request(t, a, "POST", fmt.Sprintf("/api/lots/%d/auctions", lotID), seller, map[string]any{"start_price": 10000, "min_step": 1000, "deposit_amount": 1000, "starts_at": time.Now().Add(time.Minute), "ends_at": time.Now().Add(time.Hour)}, 201)
	_ = auction
	var event queuedEvent
	if err = a.DB.QueryRow(context.Background(), "SELECT id,kind,payload FROM outbox WHERE kind='LOT_PUBLISHED'").Scan(&event.ID, &event.Kind, &event.Payload); err != nil {
		t.Fatal(err)
	}
	if err = a.consumeEvent(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if err = a.consumeEvent(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if count(t, a, "SELECT count(*) FROM notifications WHERE event_id=$1", event.ID) != 1 {
		t.Fatal("redelivery duplicated notification")
	}
}
func TestIntegrationWebSocketAndHTTPAdapter(t *testing.T) {
	a := testApp(t)
	_, seller := registerTestUser(t, a, "seller")
	auction := makeAuction(t, a, seller, time.Minute)
	server := httptest.NewServer(a.Routes())
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial(strings.Replace(server.URL, "http://", "ws://", 1)+fmt.Sprintf("/ws/auctions/%d", auction), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var message map[string]any
	if err = conn.ReadJSON(&message); err != nil || message["type"] != "CONNECTED" {
		t.Fatalf("websocket connection: %v %+v", err, message)
	}
	if err = a.Redis.Publish(context.Background(), fmt.Sprintf("auction:%d", auction), `{"event_id":123,"kind":"BID_PLACED"}`).Err(); err != nil {
		t.Fatal(err)
	}
	if err = conn.ReadJSON(&message); err != nil || message["kind"] != "BID_PLACED" {
		t.Fatalf("websocket event: %v %+v", err, message)
	}
	var seenKey string
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenKey = r.Header.Get("Idempotency-Key")
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing provider authentication")
		}
		jsonResponse(w, 200, map[string]string{"payment_url": "https://payment.example.test/checkout"})
	}))
	defer provider.Close()
	a.Cfg.PaymentMode = "http"
	a.Cfg.PaymentURL = provider.URL
	a.Cfg.PaymentToken = "test-token"
	_, buyer := registerTestUser(t, a, "buyer")
	resp := request(t, a, "POST", fmt.Sprintf("/api/auctions/%d/participations", auction), buyer, nil, 201)
	p := resp["payment"].(map[string]any)
	if seenKey != p["id"].(string) || p["payment_url"] != "https://payment.example.test/checkout" {
		t.Fatal("provider contract mismatch")
	}
}
func request(t *testing.T, a *App, method, path, token string, body any, expected int) map[string]any {
	t.Helper()
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	a.Routes().ServeHTTP(w, r)
	if w.Code != expected {
		t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, expected, w.Body.String())
	}
	var result map[string]any
	if w.Body.Len() > 0 && w.Body.Bytes()[0] == '{' {
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
	}
	return result
}
func registerTestUser(t *testing.T, a *App, name string) (int64, string) {
	t.Helper()
	resp := request(t, a, "POST", "/api/auth/register", "", map[string]any{"login": name, "email": name + "@example.test", "password": "Test-password-123!"}, 200)
	return int64(resp["user"].(map[string]any)["id"].(float64)), resp["token"].(string)
}
func makeAuction(t *testing.T, a *App, seller string, offset time.Duration) int64 {
	t.Helper()
	lot := request(t, a, "POST", "/api/lots", seller, map[string]any{"topic_id": 1, "title": "Чаша", "description": "Тестовый лот"}, 201)
	lotID := int64(lot["id"].(float64))
	auction := request(t, a, "POST", fmt.Sprintf("/api/lots/%d/auctions", lotID), seller, map[string]any{"start_price": 10000, "min_step": 1000, "deposit_amount": 1000, "starts_at": time.Now().UTC().Add(offset), "ends_at": time.Now().UTC().Add(time.Hour)}, 201)
	return int64(auction["id"].(float64))
}
func joinPaid(t *testing.T, a *App, auction int64, token string) string {
	t.Helper()
	resp := request(t, a, "POST", fmt.Sprintf("/api/auctions/%d/participations", auction), token, nil, 201)
	p := resp["payment"].(map[string]any)
	id := p["id"].(string)
	request(t, a, "POST", "/api/dev/payments/"+id+"/confirm", token, nil, 200)
	return id
}
func execSQL(t *testing.T, a *App, sql string, args ...any) {
	t.Helper()
	if _, err := a.DB.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}
func count(t *testing.T, a *App, sql string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := a.DB.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
func TestIntegrationLifecycleAndPermissions(t *testing.T) {
	a := testApp(t)
	_, seller := registerTestUser(t, a, "seller")
	buyerID, buyer := registerTestUser(t, a, "buyer")
	_, other := registerTestUser(t, a, "other")
	auction := makeAuction(t, a, seller, -time.Second)
	request(t, a, "POST", fmt.Sprintf("/api/auctions/%d/participations", auction), seller, nil, 403)
	request(t, a, "POST", fmt.Sprintf("/api/auctions/%d/bids", auction), buyer, map[string]any{"amount": 10000}, 403)
	paymentID := joinPaid(t, a, auction, buyer)
	joinPaid(t, a, auction, other)
	request(t, a, "POST", "/api/dev/payments/"+paymentID+"/confirm", buyer, nil, 200)
	if count(t, a, "SELECT count(*) FROM deposits") != 2 || count(t, a, "SELECT count(*) FROM payment_events WHERE payment_id=$1", paymentID) != 1 {
		t.Fatal("replay duplicated deposit or event")
	}
	request(t, a, "PUT", fmt.Sprintf("/api/auctions/%d/autobid", auction), buyer, map[string]any{"initial_amount": 10000, "max_amount": 20000}, 201)
	request(t, a, "PUT", fmt.Sprintf("/api/auctions/%d/autobid", auction), buyer, map[string]any{"initial_amount": 11000, "max_amount": 30000}, 409)
	res := request(t, a, "POST", fmt.Sprintf("/api/auctions/%d/bids", auction), other, map[string]any{"amount": 11000}, 201)
	if int64(res["leader_id"].(float64)) != buyerID || res["current_price"].(float64) != 12000 {
		t.Fatalf("proxy did not counter: %+v", res)
	}
	public := request(t, a, "GET", fmt.Sprintf("/api/auctions/%d", auction), "", nil, 200)
	raw, _ := json.Marshal(public)
	if bytes.Contains(raw, []byte("max_amount")) {
		t.Fatal("private proxy limit leaked")
	}
	execSQL(t, a, "UPDATE auctions SET ends_at=clock_timestamp()-interval '1 second' WHERE id=$1", auction)
	if _, err := a.lifecycleTick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.lifecycleTick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if count(t, a, "SELECT count(*) FROM deals WHERE auction_id=$1", auction) != 1 {
		t.Fatal("deal must be created exactly once")
	}
	dealID := count(t, a, "SELECT id FROM deals WHERE auction_id=$1", auction)
	request(t, a, "GET", fmt.Sprintf("/api/deals/%d", dealID), other, nil, 404)
	request(t, a, "PUT", fmt.Sprintf("/api/deals/%d/address", dealID), buyer, map[string]any{"address": "Санкт-Петербург, ул. Тестовая, 1"}, 409)
	p := request(t, a, "POST", fmt.Sprintf("/api/deals/%d/payment", dealID), buyer, nil, 200)
	request(t, a, "POST", "/api/dev/payments/"+p["id"].(string)+"/confirm", buyer, nil, 200)
	request(t, a, "PUT", fmt.Sprintf("/api/deals/%d/address", dealID), buyer, map[string]any{"address": "Санкт-Петербург, ул. Тестовая, 1"}, 204)
	request(t, a, "PATCH", fmt.Sprintf("/api/deals/%d/shipment", dealID), other, map[string]any{"status": "SHIPPED"}, 403)
	request(t, a, "PATCH", fmt.Sprintf("/api/deals/%d/shipment", dealID), seller, map[string]any{"status": "SHIPPED", "tracking_number": "RU12345"}, 204)
	request(t, a, "POST", fmt.Sprintf("/api/deals/%d/close", dealID), buyer, map[string]any{"review": "Получено"}, 204)
	execSQL(t, a, "UPDATE outbox SET delivered_at=now() WHERE kind NOT IN ('REFUND_DEPOSIT','REFUND_PAYMENT')")
	for i := 0; i < 5; i++ {
		worked, err := a.deliverOutbox(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if !worked {
			break
		}
	}
	if count(t, a, "SELECT count(*) FROM deposits WHERE status='REFUNDED'") != 2 {
		t.Fatal("deposits not refunded")
	}
	if _, err := a.DB.Exec(context.Background(), "UPDATE bids SET amount=1"); err == nil {
		t.Fatal("history is mutable")
	}
}
func TestIntegrationConcurrentBidsAndExtension(t *testing.T) {
	a := testApp(t)
	_, seller := registerTestUser(t, a, "seller")
	_, b1 := registerTestUser(t, a, "bidder1")
	_, b2 := registerTestUser(t, a, "bidder2")
	auction := makeAuction(t, a, seller, -time.Second)
	joinPaid(t, a, auction, b1)
	joinPaid(t, a, auction, b2)
	execSQL(t, a, "UPDATE auctions SET ends_at=clock_timestamp()+interval '60 seconds' WHERE id=$1", auction)
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for _, token := range []string{b1, b2} {
		wg.Add(1)
		go func(token string) {
			defer wg.Done()
			r := httptest.NewRequest("POST", fmt.Sprintf("/api/auctions/%d/bids", auction), strings.NewReader(`{"amount":10000}`))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			a.Routes().ServeHTTP(w, r)
			codes <- w.Code
		}(token)
	}
	wg.Wait()
	close(codes)
	success, reject := 0, 0
	for code := range codes {
		if code == 201 {
			success++
		} else if code == 409 {
			reject++
		} else {
			t.Fatalf("unexpected %d", code)
		}
	}
	if success != 1 || reject != 1 || count(t, a, "SELECT count(*) FROM bids") != 1 {
		t.Fatal("concurrent bids were not serialized")
	}
	if count(t, a, "SELECT count(*) FROM outbox WHERE kind='END_TIME_EXTENDED'") != 1 {
		t.Fatal("extension not recorded")
	}
	if count(t, a, "SELECT EXTRACT(epoch FROM ends_at-clock_timestamp())::bigint FROM auctions WHERE id=$1", auction) < 175 {
		t.Fatal("end did not increase by 120 seconds")
	}
}
func TestIntegrationNoBidsAndForfeiture(t *testing.T) {
	a := testApp(t)
	_, seller := registerTestUser(t, a, "seller")
	_, buyer := registerTestUser(t, a, "buyer")
	empty := makeAuction(t, a, seller, -time.Second)
	paid := makeAuction(t, a, seller, -time.Second)
	joinPaid(t, a, paid, buyer)
	request(t, a, "POST", fmt.Sprintf("/api/auctions/%d/bids", paid), buyer, map[string]any{"amount": 10000}, 201)
	execSQL(t, a, "UPDATE auctions SET ends_at=clock_timestamp()-interval '1 second'")
	for i := 0; i < 3; i++ {
		if _, err := a.lifecycleTick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if count(t, a, "SELECT count(*) FROM deals WHERE auction_id=$1", empty) != 0 {
		t.Fatal("created deal without bids")
	}
	dealID := count(t, a, "SELECT id FROM deals WHERE auction_id=$1", paid)
	request(t, a, "POST", fmt.Sprintf("/api/deals/%d/payment", dealID), buyer, nil, 200)
	execSQL(t, a, "UPDATE deals SET payment_due_at=clock_timestamp()-interval '1 second' WHERE id=$1", dealID)
	if _, err := a.lifecycleTick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if count(t, a, "SELECT count(*) FROM deposits WHERE status='FORFEITED'") != 1 || count(t, a, "SELECT count(*) FROM deals WHERE status='FORFEITED'") != 1 {
		t.Fatal("deadline did not forfeit deposit")
	}
	var late string
	if err := a.DB.QueryRow(context.Background(), "SELECT id FROM payments WHERE deal_id=$1", dealID).Scan(&late); err != nil {
		t.Fatal(err)
	}
	request(t, a, "POST", "/api/dev/payments/"+late+"/confirm", buyer, nil, 200)
	if count(t, a, "SELECT count(*) FROM outbox WHERE kind='REFUND_PAYMENT'") != 1 {
		t.Fatal("late payment must be refunded")
	}
}
func TestIntegrationCSRFAndWebhook(t *testing.T) {
	a := testApp(t)
	_, token := registerTestUser(t, a, "buyer")
	r := httptest.NewRequest("PATCH", "/api/users/me", strings.NewReader(`{"email":"new@example.test"}`))
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(&http.Cookie{Name: "auction_session", Value: token})
	w := httptest.NewRecorder()
	a.Routes().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("missing CSRF accepted: %d", w.Code)
	}
	raw, err := a.Redis.Get(context.Background(), sessionKey(token)).Bytes()
	if err != nil {
		t.Fatal(err)
	}
	var sess session
	_ = json.Unmarshal(raw, &sess)
	r = httptest.NewRequest("PATCH", "/api/users/me", strings.NewReader(`{"email":"new@example.test"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-CSRF-Token", sess.CSRF)
	r.AddCookie(&http.Cookie{Name: "auction_session", Value: token})
	w = httptest.NewRecorder()
	a.Routes().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("valid CSRF failed: %s", w.Body.String())
	}
	_, seller := registerTestUser(t, a, "seller")
	auction := makeAuction(t, a, seller, -time.Second)
	p := request(t, a, "POST", fmt.Sprintf("/api/auctions/%d/participations", auction), token, nil, 201)["payment"].(map[string]any)
	body, _ := json.Marshal(paymentEvent{ID: "evt-test", PaymentID: p["id"].(string), Type: "paid", Amount: 1000, Currency: "RUB"})
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(a.Cfg.WebhookSecret))
	_, _ = mac.Write([]byte(stamp + "."))
	_, _ = mac.Write(body)
	for _, sig := range []string{"bad", hex.EncodeToString(mac.Sum(nil)), hex.EncodeToString(mac.Sum(nil))} {
		r = httptest.NewRequest("POST", "/api/payments/webhook", bytes.NewReader(body))
		r.Header.Set("X-Payment-Timestamp", stamp)
		r.Header.Set("X-Payment-Signature", sig)
		w = httptest.NewRecorder()
		a.Routes().ServeHTTP(w, r)
		expected := 204
		if sig == "bad" {
			expected = 401
		}
		if w.Code != expected {
			t.Fatalf("webhook got %d want %d: %s", w.Code, expected, w.Body.String())
		}
	}
	if count(t, a, "SELECT count(*) FROM payment_events WHERE id='evt-test'") != 1 {
		t.Fatal("webhook replay not idempotent")
	}
}
