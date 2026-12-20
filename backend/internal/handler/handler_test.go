package handler

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/0x2E/fusion/internal/config"
	"github.com/gin-gonic/gin"
)

func TestConfigureTrustedProxies(t *testing.T) {
	t.Run("default disables proxy trust", func(t *testing.T) {
		h := &Handler{config: &config.Config{}}
		r := gin.New()

		if err := h.configureTrustedProxies(r); err != nil {
			t.Fatalf("configureTrustedProxies() failed: %v", err)
		}
	})

	t.Run("invalid trusted proxy config returns error", func(t *testing.T) {
		h := &Handler{config: &config.Config{TrustedProxies: []string{"not-an-ip"}}}
		r := gin.New()

		if err := h.configureTrustedProxies(r); err == nil {
			t.Fatal("expected configureTrustedProxies() to fail")
		}
	})
}

// newTestHandler skips New's bcrypt hashing and re-derives the auth state by
// hand; this guards against that copy drifting from New.
func TestNewTestHandlerMatchesNew(t *testing.T) {
	cfg := &config.Config{Password: testPassword, FeverUsername: "fusion", LoginRateLimit: 10, LoginWindow: 60, LoginBlock: 300}

	st, _ := newMigratedStore(t)
	t.Cleanup(func() { _ = st.Close() })

	want, err := New(st, cfg, noopPuller{})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	got, _ := newTestHandler(t, cfg, noopPuller{})

	if got.passwordEnabled != want.passwordEnabled || got.allowAnonAPI != want.allowAnonAPI ||
		got.feverAPIKey != want.feverAPIKey || got.greaderToken != want.greaderToken {
		t.Fatalf("newTestHandler auth state drifted from New:\n got  enabled=%v anon=%v fever=%q greader=%q\n want enabled=%v anon=%v fever=%q greader=%q",
			got.passwordEnabled, got.allowAnonAPI, got.feverAPIKey, got.greaderToken,
			want.passwordEnabled, want.allowAnonAPI, want.feverAPIKey, want.greaderToken)
	}
}

func TestRecoveryMiddlewareContainsPanics(t *testing.T) {
	const secret = "dsn=postgres://admin:hunter2@db.internal/prod"

	r := newTestRouter()
	r.Use(recoveryMiddleware())
	r.GET("/boom", func(*gin.Context) { panic(secret) })
	r.GET("/ok", func(c *gin.Context) { c.String(http.StatusOK, "fine") })

	w := performRequest(r, http.MethodGet, "/boom", nil, nil)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("panicking handler status = %d, want 500", w.Code)
	}
	if strings.Contains(w.Body.String(), secret) || strings.Contains(w.Body.String(), "goroutine") {
		t.Fatalf("panic details leaked to the client: %q", w.Body.String())
	}

	// One bad request must not take the server down.
	if w := performRequest(r, http.MethodGet, "/ok", nil, nil); w.Code != http.StatusOK || w.Body.String() != "fine" {
		t.Fatalf("request after a panic = %d %q, want 200 fine", w.Code, w.Body.String())
	}
}

func TestInternalErrorHidesCause(t *testing.T) {
	const cause = "UNIQUE constraint failed: feeds.link at /var/lib/fusion/fusion.db"

	r := newTestRouter()
	r.GET("/fail", func(c *gin.Context) { internalError(c, errors.New(cause), "test") })

	w := performRequest(r, http.MethodGet, "/fail", nil, nil)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if got, want := strings.TrimSpace(w.Body.String()), `{"error":"internal server error"}`; got != want {
		t.Fatalf("body = %s, want %s", got, want)
	}
}

// End to end: a real store failure surfacing through a real route must reach
// the client as the generic message, not as SQLite or driver text.
func TestStoreFailureDoesNotLeakThroughAPI(t *testing.T) {
	h, st := newTestHandler(t, &config.Config{}, noopPuller{})
	router := h.SetupRouter()

	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	for _, target := range []string{"/api/groups", "/api/feeds", "/api/search?q=x"} {
		w := performRequest(router, http.MethodGet, target, nil, nil)
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("GET %s on a closed store = %d, want 500: %s", target, w.Code, w.Body.String())
		}
		if got, want := strings.TrimSpace(w.Body.String()), `{"error":"internal server error"}`; got != want {
			t.Fatalf("GET %s body = %s, want %s", target, got, want)
		}
	}
}
