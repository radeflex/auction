package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"auction/internal/config"
	"github.com/prometheus/client_golang/prometheus"
)

func TestDirectAPIAndFrontendOrigins(t *testing.T) {
	a := &App{Cfg: config.Config{PublicURL: "http://localhost:8080/", AllowedOrigin: "http://localhost:5173"}, Latency: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "test_cors_seconds", Help: "Test"}, []string{"route"})}
	for _, test := range []struct {
		origin string
		status int
	}{
		{"http://localhost:8080", http.StatusNoContent},
		{"http://localhost:5173", http.StatusNoContent},
		{"https://untrusted.example", http.StatusForbidden},
	} {
		t.Run(test.origin, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodOptions, "/api/lots", nil)
			r.Header.Set("Origin", test.origin)
			r.Header.Set("Access-Control-Request-Method", http.MethodPost)
			w := httptest.NewRecorder()
			a.Routes().ServeHTTP(w, r)
			if w.Code != test.status {
				t.Fatalf("status %d, want %d", w.Code, test.status)
			}
			if w.Code == http.StatusNoContent && (w.Header().Get("Access-Control-Allow-Origin") != test.origin || w.Header().Get("Access-Control-Allow-Credentials") != "true") {
				t.Fatal("cookie requests are not enabled for the allowed origin")
			}
		})
	}
}
