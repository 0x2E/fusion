package handler

import (
	"net/http"
	"strings"
	"testing"

	"github.com/0x2E/fusion/internal/config"
	"github.com/gin-gonic/gin"
)

func TestSetupRouterServesEmbeddedFrontend(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{config: &config.Config{}}
	r := h.SetupRouter()

	t.Run("serves index for root", func(t *testing.T) {
		w := performRequest(r, http.MethodGet, "/", nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", w.Code)
		}
		if contentType := w.Header().Get("Content-Type"); !strings.Contains(contentType, "text/html") {
			t.Fatalf("expected text/html content type, got %q", contentType)
		}
		if csp := w.Header().Get("Content-Security-Policy"); csp == "" {
			t.Fatal("expected Content-Security-Policy header")
		}
	})

	t.Run("serves index for client-side route", func(t *testing.T) {
		w := performRequest(r, http.MethodGet, "/feeds", nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", w.Code)
		}
		if contentType := w.Header().Get("Content-Type"); !strings.Contains(contentType, "text/html") {
			t.Fatalf("expected text/html content type, got %q", contentType)
		}
	})

	t.Run("returns 404 for unknown api path", func(t *testing.T) {
		w := performRequest(r, http.MethodGet, "/api/not-found", nil, nil)
		if w.Code != http.StatusNotFound {
			t.Fatalf("expected status 404, got %d", w.Code)
		}
	})

	t.Run("returns 404 for missing asset", func(t *testing.T) {
		w := performRequest(r, http.MethodGet, "/assets/does-not-exist-0db74db9a5.js", nil, nil)
		if w.Code != http.StatusNotFound {
			t.Fatalf("expected status 404, got %d", w.Code)
		}
	})
}

func TestSetupRouterDoesNotServeFrontendForReaderPaths(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{config: &config.Config{}}
	router := h.SetupRouter()

	for _, target := range []string{
		"/reader/not-registered",
		"/accounts/not-registered",
	} {
		w := performRequest(router, http.MethodGet, target, nil, nil)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s: expected 404, got %d", target, w.Code)
		}
		if contentType := w.Header().Get("Content-Type"); strings.Contains(contentType, "text/html") {
			t.Fatalf("%s: expected no SPA fallback, got %q", target, contentType)
		}
	}
}

func TestFrontendSecurityHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{config: &config.Config{}}
	r := h.SetupRouter()

	want := map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "no-referrer",
	}

	for _, target := range []string{"/", "/feeds"} {
		t.Run(target, func(t *testing.T) {
			w := performRequest(r, http.MethodGet, target, nil, nil)
			if w.Code != http.StatusOK {
				t.Fatalf("GET %s = %d, want 200", target, w.Code)
			}
			for name, value := range want {
				if got := w.Header().Get(name); got != value {
					t.Errorf("%s = %q, want %q", name, got, value)
				}
			}
			if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
				t.Errorf("Content-Security-Policy = %q, want it to forbid framing", csp)
			}
		})
	}
}

// The SPA fallback exists for page navigations only. A write to an unknown path
// must not be answered with the HTML shell, which would hide client bugs and
// make every URL look like a valid endpoint.
func TestSetupRouterDoesNotServeFrontendForWrites(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{config: &config.Config{}}
	r := h.SetupRouter()

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			w := performRequest(r, method, "/nonexistent", nil, nil)
			if w.Code != http.StatusNotFound {
				t.Fatalf("%s /nonexistent = %d, want 404", method, w.Code)
			}
			if contentType := w.Header().Get("Content-Type"); strings.Contains(contentType, "text/html") {
				t.Fatalf("%s /nonexistent served HTML (%q), want no SPA fallback", method, contentType)
			}
		})
	}
}
