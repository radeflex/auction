package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestSwaggerRoutes(t *testing.T) {
	a := &App{Latency: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "test_swagger_seconds", Help: "Test"}, []string{"route"})}
	h := a.Routes()
	for _, test := range []struct{ path, contentType, fragment string }{
		{"/swagger/", "text/html", "swagger-init.js"},
		{"/swagger/swagger-ui.css", "text/css", "swagger-ui"},
		{"/swagger/swagger-ui-bundle.js", "javascript", "SwaggerUIBundle"},
		{"/swagger/swagger-init.js", "javascript", "X-CSRF-Token"},
		{"/openapi.json", "application/json", "openapi"},
	} {
		t.Run(test.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, test.path, nil))
			if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), test.contentType) || !strings.Contains(w.Body.String(), test.fragment) {
				t.Fatalf("unexpected response: %d %s", w.Code, w.Header().Get("Content-Type"))
			}
		})
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/docs", nil))
	if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != "/swagger/" {
		t.Fatal("docs alias does not redirect to Swagger UI")
	}
}
