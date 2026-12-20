package handler

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0x2E/fusion/internal/config"
)

const oidcTestClientID = "fusion"

var oidcSigningKey = sync.OnceValue(func() *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return key
})

// fullOIDCProvider is an OpenID provider that mints real RS256 ID tokens, so
// a callback can be driven all the way to a session. The older oidcTestServer
// in auth_modes_test.go always fails the exchange and only records it.
type fullOIDCProvider struct {
	*httptest.Server

	mu     sync.Mutex
	claims map[string]any // merged over the default valid claims
}

func newFullOIDCProvider(t *testing.T, claims map[string]any) *fullOIDCProvider {
	t.Helper()

	p := &fullOIDCProvider{claims: claims}
	p.Server = httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(p.Close)
	return p
}

func (p *fullOIDCProvider) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer":                 p.URL,
			"authorization_endpoint": p.URL + "/authorize",
			"token_endpoint":         p.URL + "/token",
			"jwks_uri":               p.URL + "/jwks",
		})
	case "/jwks":
		pub := oidcSigningKey().PublicKey
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA",
			"use": "sig",
			"alg": "RS256",
			"kid": "test-key",
			"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
			"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
		}}})
	case "/token":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access",
			"token_type":   "Bearer",
			"expires_in":   3600,
			"id_token":     p.mintIDToken(),
		})
	default:
		http.NotFound(w, r)
	}
}

func (p *fullOIDCProvider) mintIDToken() string {
	now := time.Now()
	claims := map[string]any{
		"iss":   p.URL,
		"aud":   oidcTestClientID,
		"sub":   "subject-1",
		"email": "user@example.com",
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	}
	p.mu.Lock()
	for k, v := range p.claims {
		claims[k] = v
	}
	p.mu.Unlock()

	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "test-key"})
	payload, err := json.Marshal(claims)
	if err != nil {
		panic(err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, oidcSigningKey(), crypto.SHA256, digest[:])
	if err != nil {
		panic(err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func newOIDCSessionRouter(t *testing.T, provider *fullOIDCProvider, allowedUser string) http.Handler {
	t.Helper()

	h := newAuthModeTestHandler(t, &config.Config{
		OIDCIssuer:       provider.URL,
		OIDCClientID:     oidcTestClientID,
		OIDCClientSecret: "secret",
		OIDCAllowedUser:  allowedUser,
	})
	return h.SetupRouter()
}

// beginOIDCLogin calls the login endpoint and returns the issued state.
func beginOIDCLogin(t *testing.T, router http.Handler) string {
	t.Helper()

	w := performRequest(router, http.MethodGet, "/api/oidc/login", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/oidc/login = %d: %s", w.Code, w.Body.String())
	}
	var payload struct {
		Data struct {
			AuthURL string `json:"auth_url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal login response: %v", err)
	}
	authURL, err := url.Parse(payload.Data.AuthURL)
	if err != nil {
		t.Fatalf("parse auth url: %v", err)
	}
	state := authURL.Query().Get("state")
	if state == "" {
		t.Fatalf("auth url %q has no state", payload.Data.AuthURL)
	}
	return state
}

func callbackTarget(prefix, state, code string) string {
	q := url.Values{}
	if state != "" {
		q.Set("state", state)
	}
	if code != "" {
		q.Set("code", code)
	}
	return prefix + "/oidc/callback?" + q.Encode()
}

func responseCookie(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func assertOIDCFailure(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()

	if w.Code != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d, want 307", w.Code)
	}
	if got := w.Header().Get("Location"); got != "/login?error=oidc_failed" {
		t.Fatalf("Location = %q, want /login?error=oidc_failed", got)
	}
	if c := responseCookie(w, "session"); c != nil {
		t.Fatalf("a failed login must not set a session cookie, got %q", c.Value)
	}
}

func TestOIDCCallbackCreatesWorkingSession(t *testing.T) {
	provider := newFullOIDCProvider(t, nil)
	router := newOIDCSessionRouter(t, provider, "")

	// OIDC-only mode has no anonymous access, so the cookie is what grants it.
	if w := performRequest(router, http.MethodGet, "/api/groups", nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/groups without a session = %d, want 401", w.Code)
	}

	state := beginOIDCLogin(t, router)
	w := performRequest(router, http.MethodGet, callbackTarget("/api", state, "code"), nil, nil)

	if w.Code != http.StatusTemporaryRedirect {
		t.Fatalf("callback status = %d, want 307: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Location"); got != "/" {
		t.Fatalf("Location = %q, want /", got)
	}
	cookie := responseCookie(w, "session")
	if cookie == nil || cookie.Value == "" {
		t.Fatalf("expected a session cookie, got %q", w.Header().Get("Set-Cookie"))
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Fatalf("cookie attributes = %+v, want HttpOnly, SameSite=Lax, Path=/", cookie)
	}

	if w := performRequest(router, http.MethodGet, "/api/groups", nil, nil, cookie); w.Code != http.StatusOK {
		t.Fatalf("GET /api/groups with the OIDC session = %d, want 200: %s", w.Code, w.Body.String())
	}
	if w := performRequest(router, http.MethodGet, "/api/sessions", nil, nil, cookie); w.Code != http.StatusNoContent {
		t.Fatalf("GET /api/sessions with the OIDC session = %d, want 204", w.Code)
	}

	// The session is revocable like a password session.
	if w := performRequest(router, http.MethodDelete, "/api/sessions", nil, nil, cookie); w.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/sessions = %d, want 204", w.Code)
	}
	if w := performRequest(router, http.MethodGet, "/api/groups", nil, nil, cookie); w.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/groups after logout = %d, want 401", w.Code)
	}
}

func TestOIDCCallbackCompatibilityRoute(t *testing.T) {
	provider := newFullOIDCProvider(t, nil)
	router := newOIDCSessionRouter(t, provider, "")

	state := beginOIDCLogin(t, router)
	w := performRequest(router, http.MethodGet, callbackTarget("", state, "code"), nil, nil)

	if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != "/" {
		t.Fatalf("GET /oidc/callback = %d Location %q, want 307 /", w.Code, w.Header().Get("Location"))
	}
	cookie := responseCookie(w, "session")
	if cookie == nil {
		t.Fatal("expected a session cookie from the compatibility route")
	}
	if w := performRequest(router, http.MethodGet, "/api/groups", nil, nil, cookie); w.Code != http.StatusOK {
		t.Fatalf("GET /api/groups with the session = %d, want 200", w.Code)
	}
}

func TestOIDCCallbackRejectsBadRequests(t *testing.T) {
	provider := newFullOIDCProvider(t, nil)
	router := newOIDCSessionRouter(t, provider, "")
	state := beginOIDCLogin(t, router)

	tests := []struct {
		name   string
		target string
	}{
		{name: "no parameters", target: "/api/oidc/callback"},
		{name: "missing code", target: callbackTarget("/api", state, "")},
		{name: "missing state", target: callbackTarget("/api", "", "code")},
		{name: "unknown state", target: callbackTarget("/api", "never-issued", "code")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertOIDCFailure(t, performRequest(router, http.MethodGet, tt.target, nil, nil))
		})
	}

	// None of the rejections above may have consumed the legitimate state.
	w := performRequest(router, http.MethodGet, callbackTarget("/api", state, "code"), nil, nil)
	if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != "/" {
		t.Fatalf("legitimate callback after bad requests = %d Location %q, want 307 /", w.Code, w.Header().Get("Location"))
	}
}

func TestOIDCCallbackRejectsReplayedState(t *testing.T) {
	provider := newFullOIDCProvider(t, nil)
	router := newOIDCSessionRouter(t, provider, "")

	state := beginOIDCLogin(t, router)
	target := callbackTarget("/api", state, "code")

	if w := performRequest(router, http.MethodGet, target, nil, nil); w.Header().Get("Location") != "/" {
		t.Fatalf("first callback Location = %q, want /", w.Header().Get("Location"))
	}
	assertOIDCFailure(t, performRequest(router, http.MethodGet, target, nil, nil))
}

func TestOIDCCallbackEnforcesAllowedUser(t *testing.T) {
	tests := []struct {
		name        string
		allowedUser string
		wantSession bool
	}{
		{name: "email matches", allowedUser: "user@example.com", wantSession: true},
		{name: "sub matches", allowedUser: "subject-1", wantSession: true},
		{name: "another account is refused", allowedUser: "owner@example.com"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := newFullOIDCProvider(t, nil)
			router := newOIDCSessionRouter(t, provider, tt.allowedUser)

			state := beginOIDCLogin(t, router)
			w := performRequest(router, http.MethodGet, callbackTarget("/api", state, "code"), nil, nil)

			if !tt.wantSession {
				assertOIDCFailure(t, w)
				return
			}
			cookie := responseCookie(w, "session")
			if w.Header().Get("Location") != "/" || cookie == nil {
				t.Fatalf("expected a session, got Location %q cookie %v", w.Header().Get("Location"), cookie)
			}
			if w := performRequest(router, http.MethodGet, "/api/groups", nil, nil, cookie); w.Code != http.StatusOK {
				t.Fatalf("GET /api/groups = %d, want 200", w.Code)
			}
		})
	}
}

// Every login must mint its own session ID, never reuse or derive one from the
// IdP identity.
func TestOIDCCallbackSessionsAreIndependent(t *testing.T) {
	provider := newFullOIDCProvider(t, nil)
	router := newOIDCSessionRouter(t, provider, "")

	first := responseCookie(performRequest(router, http.MethodGet, callbackTarget("/api", beginOIDCLogin(t, router), "code"), nil, nil), "session")
	second := responseCookie(performRequest(router, http.MethodGet, callbackTarget("/api", beginOIDCLogin(t, router), "code"), nil, nil), "session")
	if first == nil || second == nil || first.Value == second.Value {
		t.Fatalf("expected two distinct session cookies, got %v and %v", first, second)
	}
}

func TestOIDCEndpointsAbsentWithoutOIDC(t *testing.T) {
	h, _ := newTestHandler(t, &config.Config{Password: testPassword}, noopPuller{})
	router := h.SetupRouter()

	for _, target := range []string{"/api/oidc/login", "/api/oidc/callback?state=a&code=b"} {
		w := performRequest(router, http.MethodGet, target, nil, nil)
		if w.Code != http.StatusNotFound {
			t.Fatalf("GET %s without OIDC = %d, want 404", target, w.Code)
		}
	}

	// Called directly (as when routes are misconfigured) the handlers must
	// refuse rather than dereference a nil authenticator.
	direct := newTestRouter()
	direct.GET("/login", h.oidcLogin)
	direct.GET("/callback", h.oidcCallback)
	for _, target := range []string{"/login", "/callback?state=a&code=b"} {
		w := performRequest(direct, http.MethodGet, target, nil, nil)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("GET %s without OIDC = %d, want 400", target, w.Code)
		}
	}
}

func TestNewFailsWhenOIDCDiscoveryUnreachable(t *testing.T) {
	provider := newFullOIDCProvider(t, nil)
	issuer := provider.URL
	provider.Close()

	st, _ := newMigratedStore(t)
	t.Cleanup(func() { _ = st.Close() })

	h, err := New(st, &config.Config{
		OIDCIssuer:       issuer,
		OIDCClientID:     oidcTestClientID,
		OIDCClientSecret: "secret",
		FeverUsername:    "fusion",
		LoginRateLimit:   10,
		LoginWindow:      60,
		LoginBlock:       300,
	}, noopPuller{})
	if err == nil {
		t.Fatalf("expected New to fail when the OIDC provider is unreachable, got handler %v", h)
	}
	if h != nil {
		t.Fatalf("expected a nil handler on error, got %v", h)
	}
	if !strings.Contains(err.Error(), "initialize OIDC") {
		t.Fatalf("error = %q, want it to name the OIDC initialization", err)
	}
}
