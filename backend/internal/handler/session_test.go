package handler

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0x2E/fusion/internal/auth"
	"github.com/0x2E/fusion/internal/config"
	"github.com/gin-gonic/gin"
)

// loginTestHash is a production-cost (bcrypt.DefaultCost) hash of testPassword,
// shared by the login cases so the cost is paid once instead of per subtest.
var loginTestHash = sync.OnceValues(func() (string, error) {
	return auth.HashPassword(testPassword)
})

func newTestSessionHandler() *Handler {
	return &Handler{
		sessions: make(map[string]int64),
		limiter:  newLoginLimiter(10, 60, 300),
	}
}

func TestLogin(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCookie bool
	}{
		{
			name:       "rejects missing password field",
			body:       `{}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "accepts correct password when configured",
			body:       `{"password":"secret"}`,
			wantStatus: http.StatusOK,
			wantCookie: true,
		},
		{
			name:       "rejects wrong password when configured",
			body:       `{"password":"wrong"}`,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "rejects empty password when configured",
			body:       `{"password":""}`,
			wantStatus: http.StatusUnauthorized,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hash, err := loginTestHash()
			if err != nil {
				t.Fatalf("hash password: %v", err)
			}
			h := newTestSessionHandler()
			h.passwordHash = hash

			r := newTestRouter()
			r.POST("/api/sessions", h.login)
			w := performRequest(
				r,
				http.MethodPost,
				"/api/sessions",
				strings.NewReader(tt.body),
				map[string]string{"Content-Type": "application/json"},
			)

			if w.Code != tt.wantStatus {
				t.Fatalf("expected status %d, got %d", tt.wantStatus, w.Code)
			}
			if !tt.wantCookie {
				return
			}
			if cookie := w.Header().Get("Set-Cookie"); !strings.Contains(cookie, "session=") {
				t.Fatalf("expected session cookie to be set, got %q", cookie)
			}
		})
	}
}

func TestAuthMiddleware(t *testing.T) {
	tests := []struct {
		name          string
		token         string
		expiresAt     int64
		wantStatus    int
		wantStillLive bool
		allowAnonAPI  bool
	}{
		{
			name:          "rejects expired session and cleans it",
			token:         "expired",
			expiresAt:     time.Now().Add(-time.Minute).Unix(),
			wantStatus:    http.StatusUnauthorized,
			wantStillLive: false,
		},
		{
			name:          "allows valid session",
			token:         "valid",
			expiresAt:     time.Now().Add(time.Minute).Unix(),
			wantStatus:    http.StatusOK,
			wantStillLive: true,
		},
		{
			name:          "allows requests when auth is disabled",
			wantStatus:    http.StatusOK,
			wantStillLive: false,
			allowAnonAPI:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newTestSessionHandler()
			h.allowAnonAPI = tt.allowAnonAPI
			if tt.token != "" && tt.expiresAt != 0 {
				h.sessions[tt.token] = tt.expiresAt
			}

			r := newTestRouter()
			r.Use(h.authMiddleware())
			r.GET("/api/protected", func(c *gin.Context) {
				c.Status(http.StatusOK)
			})
			w := performRequest(
				r,
				http.MethodGet,
				"/api/protected",
				nil,
				nil,
				&http.Cookie{Name: "session", Value: tt.token},
			)

			if w.Code != tt.wantStatus {
				t.Fatalf("expected status %d, got %d", tt.wantStatus, w.Code)
			}

			_, ok := h.sessions[tt.token]
			if ok != tt.wantStillLive {
				t.Fatalf("session exists = %v, want %v", ok, tt.wantStillLive)
			}
		})
	}
}

func TestSessionStatus(t *testing.T) {
	tests := []struct {
		name         string
		token        string
		expiresAt    int64
		allowAnonAPI bool
		wantStatus   int
	}{
		{
			name:       "no cookie",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "session not in store",
			token:      "unknown",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "expired session",
			token:      "expired",
			expiresAt:  time.Now().Add(-time.Minute).Unix(),
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "valid session",
			token:      "valid",
			expiresAt:  time.Now().Add(time.Minute).Unix(),
			wantStatus: http.StatusNoContent,
		},
		{
			name:         "auth disabled",
			allowAnonAPI: true,
			wantStatus:   http.StatusNoContent,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newTestSessionHandler()
			h.allowAnonAPI = tt.allowAnonAPI
			if tt.token != "" && tt.expiresAt != 0 {
				h.sessions[tt.token] = tt.expiresAt
			}

			r := newTestRouter()
			r.GET("/api/sessions", h.sessionStatus)
			w := performRequest(
				r,
				http.MethodGet,
				"/api/sessions",
				nil,
				nil,
				&http.Cookie{Name: "session", Value: tt.token},
			)

			if w.Code != tt.wantStatus {
				t.Fatalf("expected status %d, got %d", tt.wantStatus, w.Code)
			}
		})
	}
}

func newSessionRouter(t *testing.T, cfg *config.Config) (*Handler, http.Handler) {
	t.Helper()

	cfg.Password = testPassword
	h, _ := newTestHandler(t, cfg, noopPuller{})
	return h, h.SetupRouter()
}

// postLogin submits a password from the given client address.
func postLogin(router http.Handler, password, remoteAddr string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/sessions", strings.NewReader(`{"password":"`+password+`"}`))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestLogoutInvalidatesSessionServerSide(t *testing.T) {
	h, router := newSessionRouter(t, &config.Config{})
	cookie := loginSessionCookie(t, router, testPassword)

	if w := performRequest(router, http.MethodGet, "/api/groups", nil, nil, cookie); w.Code != http.StatusOK {
		t.Fatalf("GET /api/groups before logout = %d, want 200", w.Code)
	}

	w := performRequest(router, http.MethodDelete, "/api/sessions", nil, nil, cookie)
	if w.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/sessions = %d, want 204", w.Code)
	}

	cleared := responseCookie(w, "session")
	if cleared == nil {
		t.Fatalf("expected logout to clear the session cookie, got %q", w.Header().Get("Set-Cookie"))
	}
	if cleared.MaxAge >= 0 || cleared.Value != "" {
		t.Fatalf("cleared cookie = %+v, want an empty value and MaxAge < 0", cleared)
	}
	if !cleared.HttpOnly || cleared.Path != "/" {
		t.Fatalf("cleared cookie = %+v, want HttpOnly and Path=/ so the browser drops the original", cleared)
	}

	// A client that kept the old cookie must be locked out: clearing the
	// browser copy alone would leave a stolen cookie valid for 30 days.
	if w := performRequest(router, http.MethodGet, "/api/groups", nil, nil, cookie); w.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/groups with the old cookie = %d, want 401", w.Code)
	}
	if w := performRequest(router, http.MethodGet, "/api/sessions", nil, nil, cookie); w.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/sessions with the old cookie = %d, want 401", w.Code)
	}
	h.mu.RLock()
	remaining := len(h.sessions)
	h.mu.RUnlock()
	if remaining != 0 {
		t.Fatalf("expected the session to be deleted from the server, %d remain", remaining)
	}
}

func TestLogoutKeepsOtherSessions(t *testing.T) {
	_, router := newSessionRouter(t, &config.Config{})
	first := loginSessionCookie(t, router, testPassword)
	second := loginSessionCookie(t, router, testPassword)

	performRequest(router, http.MethodDelete, "/api/sessions", nil, nil, first)

	if w := performRequest(router, http.MethodGet, "/api/groups", nil, nil, second); w.Code != http.StatusOK {
		t.Fatalf("the other session = %d after logout, want 200", w.Code)
	}
}

func TestLogoutWithoutSessionStillSucceeds(t *testing.T) {
	_, router := newSessionRouter(t, &config.Config{})

	w := performRequest(router, http.MethodDelete, "/api/sessions", nil, nil)
	if w.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/sessions without a cookie = %d, want 204", w.Code)
	}
	if cleared := responseCookie(w, "session"); cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("expected a clearing cookie, got %q", w.Header().Get("Set-Cookie"))
	}
}

func TestLoginRateLimit(t *testing.T) {
	const limit = 3
	_, router := newSessionRouter(t, &config.Config{LoginRateLimit: limit, LoginWindow: 60, LoginBlock: 300})
	const client = "198.51.100.7:4000"

	for i := 1; i <= limit; i++ {
		if w := postLogin(router, "wrong", client, nil); w.Code != http.StatusUnauthorized {
			t.Fatalf("failed attempt %d = %d, want 401", i, w.Code)
		}
	}

	w := postLogin(router, "wrong", client, nil)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("attempt after %d failures = %d, want 429", limit, w.Code)
	}
	retryAfter, err := strconv.Atoi(w.Header().Get("Retry-After"))
	if err != nil || retryAfter <= 0 || retryAfter > 300 {
		t.Fatalf("Retry-After = %q, want 1..300 seconds", w.Header().Get("Retry-After"))
	}

	// The lockout must hold even for the right password, or it only slows
	// guessing down instead of stopping it.
	if w := postLogin(router, testPassword, client, nil); w.Code != http.StatusTooManyRequests {
		t.Fatalf("correct password during lockout = %d, want 429", w.Code)
	}

	// Another client is unaffected.
	if w := postLogin(router, testPassword, "198.51.100.8:4000", nil); w.Code != http.StatusOK {
		t.Fatalf("other client login = %d, want 200", w.Code)
	}
}

func TestLoginSuccessResetsFailureCount(t *testing.T) {
	const limit = 3
	_, router := newSessionRouter(t, &config.Config{LoginRateLimit: limit, LoginWindow: 60, LoginBlock: 300})
	const client = "198.51.100.9:4000"

	attempts := []struct {
		password string
		want     int
	}{
		{"wrong", http.StatusUnauthorized},
		{"wrong", http.StatusUnauthorized},
		{testPassword, http.StatusOK},
		// Without the reset this would be the third failure and the next
		// attempt would be locked out; with it the count restarts at one.
		{"wrong", http.StatusUnauthorized},
		{"wrong", http.StatusUnauthorized},
		{"wrong", http.StatusUnauthorized},
		{"wrong", http.StatusTooManyRequests},
	}
	for i, a := range attempts {
		if w := postLogin(router, a.password, client, nil); w.Code != a.want {
			t.Fatalf("attempt %d (%q) = %d, want %d", i+1, a.password, w.Code, a.want)
		}
	}
}

func TestLoginCookieAttributes(t *testing.T) {
	tests := []struct {
		name       string
		headers    map[string]string
		wantSecure bool
	}{
		{name: "plain http", wantSecure: false},
		{name: "behind an https proxy", headers: map[string]string{"X-Forwarded-Proto": "https"}, wantSecure: true},
		{name: "forwarded http", headers: map[string]string{"X-Forwarded-Proto": "http"}, wantSecure: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, router := newSessionRouter(t, &config.Config{})

			before := time.Now().Unix()
			w := postLogin(router, testPassword, "", tt.headers)
			if w.Code != http.StatusOK {
				t.Fatalf("login = %d, want 200", w.Code)
			}

			cookie := responseCookie(w, "session")
			if cookie == nil {
				t.Fatal("expected a session cookie")
			}
			if !cookie.HttpOnly {
				t.Error("session cookie must be HttpOnly")
			}
			if cookie.SameSite != http.SameSiteLaxMode {
				t.Errorf("SameSite = %v, want Lax", cookie.SameSite)
			}
			if cookie.Secure != tt.wantSecure {
				t.Errorf("Secure = %v, want %v", cookie.Secure, tt.wantSecure)
			}
			if cookie.Path != "/" {
				t.Errorf("Path = %q, want /", cookie.Path)
			}
			if cookie.MaxAge != int(sessionTTL.Seconds()) {
				t.Errorf("MaxAge = %d, want %d", cookie.MaxAge, int(sessionTTL.Seconds()))
			}

			// The server-side lifetime must match what the cookie promises.
			h.mu.RLock()
			expiresAt, ok := h.sessions[cookie.Value]
			h.mu.RUnlock()
			if !ok {
				t.Fatal("expected the cookie value to be a stored session")
			}
			if want := before + int64(sessionTTL.Seconds()); expiresAt < want || expiresAt > want+5 {
				t.Errorf("session expires at %d, want about %d", expiresAt, want)
			}
		})
	}
}

func TestLogoutCookieKeepsSecureAttribute(t *testing.T) {
	_, router := newSessionRouter(t, &config.Config{})

	w := performRequest(router, http.MethodDelete, "/api/sessions", nil, map[string]string{"X-Forwarded-Proto": "https"})
	cleared := responseCookie(w, "session")
	if cleared == nil || !cleared.Secure {
		t.Fatalf("expected the clearing cookie to be Secure behind https, got %q", w.Header().Get("Set-Cookie"))
	}
}

func TestSweepExpiredSessions(t *testing.T) {
	now := time.Now().Unix()
	newHandler := func(lastSweep int64) *Handler {
		h := newTestSessionHandler()
		h.lastSweep = lastSweep
		h.sessions["expired-a"] = now - 10
		h.sessions["expired-b"] = now
		h.sessions["live"] = now + 3600
		return h
	}

	t.Run("removes every expired session", func(t *testing.T) {
		h := newHandler(0)

		h.mu.Lock()
		h.sweepExpiredSessionsLocked(now)
		h.mu.Unlock()

		if len(h.sessions) != 1 {
			t.Fatalf("sessions after sweep = %v, want only the live one", h.sessions)
		}
		if _, ok := h.sessions["live"]; !ok {
			t.Fatal("the live session was swept")
		}
		if h.lastSweep != now {
			t.Fatalf("lastSweep = %d, want %d", h.lastSweep, now)
		}
	})

	t.Run("is throttled inside the sweep interval", func(t *testing.T) {
		h := newHandler(now - 5)

		h.mu.Lock()
		h.sweepExpiredSessionsLocked(now)
		h.mu.Unlock()

		if len(h.sessions) != 3 {
			t.Fatalf("a sweep inside the interval must be a no-op, sessions = %v", h.sessions)
		}
	})

	t.Run("runs again once the interval has passed", func(t *testing.T) {
		h := newHandler(now - int64(sessionSweepInterval.Seconds()))

		h.mu.Lock()
		h.sweepExpiredSessionsLocked(now)
		h.mu.Unlock()

		if len(h.sessions) != 1 {
			t.Fatalf("sessions after sweep = %v, want only the live one", h.sessions)
		}
	})
}

func TestIsSessionValidEvictsExpiredSession(t *testing.T) {
	h := newTestSessionHandler()
	// lastSweep is recent so only the on-access eviction can remove the entry.
	h.lastSweep = time.Now().Unix()
	h.sessions["expired"] = time.Now().Add(-time.Second).Unix()

	if h.isSessionValid("expired") {
		t.Fatal("an expired session must not validate")
	}
	if _, ok := h.sessions["expired"]; ok {
		t.Fatal("expected the expired session to be evicted on access")
	}
	if h.isSessionValid("never-issued") {
		t.Fatal("an unknown session must not validate")
	}
}
