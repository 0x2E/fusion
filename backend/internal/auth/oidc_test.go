package auth

import (
	"context"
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
)

const (
	testClientID    = "fusion-test"
	testRedirectURI = "https://fusion.example.com/api/oidc/callback"
	testKeyID       = "test-key"
)

// Key generation dominates these tests under -race, so both keys are shared.
// attackerKey is never published in the JWKS; tokens signed with it must fail.
var (
	testSigningKey = sync.OnceValue(mustGenerateKey)
	attackerKey    = sync.OnceValue(mustGenerateKey)
)

func mustGenerateKey() *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return key
}

// idpBehavior is what the fake provider's token endpoint returns next.
type idpBehavior struct {
	// claims are merged over valid defaults, so a test only names what it breaks.
	claims map[string]any
	// signWith overrides the key that signs the ID token.
	signWith *rsa.PrivateKey
	// omitIDToken answers the exchange with an access token only.
	omitIDToken bool
}

// fakeIdP is a minimal OpenID provider: discovery, JWKS and a token endpoint
// that mints real RS256 ID tokens, so go-oidc verifies them end to end.
type fakeIdP struct {
	*httptest.Server

	mu       sync.Mutex
	behavior idpBehavior
	// tokenForm is the last token request, for PKCE and redirect_uri checks.
	tokenForm url.Values
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()

	idp := &fakeIdP{}
	idp.Server = httptest.NewServer(http.HandlerFunc(idp.serve))
	t.Cleanup(idp.Close)
	return idp
}

func (idp *fakeIdP) setBehavior(b idpBehavior) {
	idp.mu.Lock()
	defer idp.mu.Unlock()
	idp.behavior = b
}

func (idp *fakeIdP) lastTokenForm() url.Values {
	idp.mu.Lock()
	defer idp.mu.Unlock()
	return idp.tokenForm
}

func (idp *fakeIdP) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer":                 idp.URL,
			"authorization_endpoint": idp.URL + "/authorize",
			"token_endpoint":         idp.URL + "/token",
			"jwks_uri":               idp.URL + "/jwks",
		})
	case "/jwks":
		pub := testSigningKey().PublicKey
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA",
			"use": "sig",
			"alg": "RS256",
			"kid": testKeyID,
			"n":   b64(pub.N.Bytes()),
			"e":   b64(big.NewInt(int64(pub.E)).Bytes()),
		}}})
	case "/token":
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		idp.mu.Lock()
		idp.tokenForm = r.PostForm
		b := idp.behavior
		idp.mu.Unlock()

		resp := map[string]any{"access_token": "access", "token_type": "Bearer", "expires_in": 3600}
		if !b.omitIDToken {
			resp["id_token"] = idp.mintIDToken(b)
		}
		_ = json.NewEncoder(w).Encode(resp)
	default:
		http.NotFound(w, r)
	}
}

func (idp *fakeIdP) mintIDToken(b idpBehavior) string {
	now := time.Now()
	claims := map[string]any{
		"iss":   idp.URL,
		"aud":   testClientID,
		"sub":   "subject-1",
		"email": "user@example.com",
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	}
	for k, v := range b.claims {
		claims[k] = v
	}

	key := b.signWith
	if key == nil {
		key = testSigningKey()
	}
	return signRS256(key, claims)
}

func b64(raw []byte) string { return base64.RawURLEncoding.EncodeToString(raw) }

// signRS256 builds a compact JWS with the standard library only, keeping the
// tests independent of go-jose, which go-oidc uses to verify.
func signRS256(key *rsa.PrivateKey, claims map[string]any) string {
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": testKeyID})
	payload, err := json.Marshal(claims)
	if err != nil {
		panic(err)
	}

	signingInput := b64(header) + "." + b64(payload)
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		panic(err)
	}
	return signingInput + "." + b64(sig)
}

func newTestAuthenticator(t *testing.T, idp *fakeIdP) *OIDCAuthenticator {
	t.Helper()

	a, err := NewOIDC(context.Background(), idp.URL, testClientID, "secret")
	if err != nil {
		t.Fatalf("NewOIDC: %v", err)
	}
	return a
}

// startLogin runs AuthURL and returns the issued state and the parsed URL.
func startLogin(t *testing.T, a *OIDCAuthenticator) (string, *url.URL) {
	t.Helper()

	raw, err := a.AuthURL(testRedirectURI)
	if err != nil {
		t.Fatalf("AuthURL: %v", err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse auth url: %v", err)
	}
	state := u.Query().Get("state")
	if state == "" {
		t.Fatalf("auth url %q has no state", raw)
	}
	return state, u
}

func TestNewOIDCDiscoveryFailures(t *testing.T) {
	t.Run("unreachable issuer", func(t *testing.T) {
		idp := newFakeIdP(t)
		issuer := idp.URL
		idp.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := NewOIDC(ctx, issuer, testClientID, "secret")
		if err == nil {
			t.Fatal("expected discovery against a closed server to fail")
		}
		if !strings.Contains(err.Error(), "oidc provider discovery") {
			t.Fatalf("error = %q, want discovery context", err)
		}
	})

	t.Run("issuer mismatch", func(t *testing.T) {
		// A discovery document that names a different issuer than the one
		// configured must be refused, or any host could impersonate an IdP.
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]string{
				"issuer":                 "https://other.example.com",
				"authorization_endpoint": "https://other.example.com/authorize",
				"token_endpoint":         "https://other.example.com/token",
				"jwks_uri":               "https://other.example.com/jwks",
			})
		}))
		defer server.Close()

		if _, err := NewOIDC(context.Background(), server.URL, testClientID, "secret"); err == nil {
			t.Fatal("expected issuer mismatch to fail discovery")
		}
	})
}

func TestAuthURLCarriesPKCEAndRedirectURI(t *testing.T) {
	idp := newFakeIdP(t)
	a := newTestAuthenticator(t, idp)

	state, u := startLogin(t, a)
	q := u.Query()

	if got := q.Get("client_id"); got != testClientID {
		t.Fatalf("client_id = %q, want %q", got, testClientID)
	}
	if got := q.Get("redirect_uri"); got != testRedirectURI {
		t.Fatalf("redirect_uri = %q, want %q", got, testRedirectURI)
	}
	if got := q.Get("code_challenge_method"); got != "S256" {
		t.Fatalf("code_challenge_method = %q, want S256", got)
	}
	if q.Get("code_challenge") == "" {
		t.Fatal("expected a code_challenge")
	}
	if !strings.Contains(q.Get("scope"), "openid") {
		t.Fatalf("scope = %q, want it to include openid", q.Get("scope"))
	}

	// The code_verifier sent at exchange must hash to the challenge in the
	// authorization URL, or the IdP would reject the PKCE binding.
	idp.setBehavior(idpBehavior{})
	if _, err := a.Callback(context.Background(), state, "code-1"); err != nil {
		t.Fatalf("Callback: %v", err)
	}
	form := idp.lastTokenForm()
	if got := s256Challenge(form.Get("code_verifier")); got != q.Get("code_challenge") {
		t.Fatalf("challenge from sent verifier = %q, want %q", got, q.Get("code_challenge"))
	}
	if got := form.Get("redirect_uri"); got != testRedirectURI {
		t.Fatalf("token exchange redirect_uri = %q, want %q", got, testRedirectURI)
	}
	if got := form.Get("code"); got != "code-1" {
		t.Fatalf("token exchange code = %q, want code-1", got)
	}
}

func TestAuthURLStatesAreUnique(t *testing.T) {
	a := newTestAuthenticator(t, newFakeIdP(t))

	seen := map[string]bool{}
	for range 20 {
		state, _ := startLogin(t, a)
		if seen[state] {
			t.Fatalf("state %q issued twice", state)
		}
		seen[state] = true
	}
}

func TestCallbackIDTokenVerification(t *testing.T) {
	tests := []struct {
		name     string
		behavior idpBehavior
		wantErr  string // substring; empty means success
	}{
		{
			name: "valid token",
		},
		{
			name:     "signed by an unknown key",
			behavior: idpBehavior{signWith: attackerKey()},
			wantErr:  "verify id_token",
		},
		{
			name:     "audience is another client",
			behavior: idpBehavior{claims: map[string]any{"aud": "someone-else"}},
			wantErr:  "verify id_token",
		},
		{
			name:     "token expired",
			behavior: idpBehavior{claims: map[string]any{"exp": time.Now().Add(-time.Hour).Unix()}},
			wantErr:  "verify id_token",
		},
		{
			name:     "issuer is another provider",
			behavior: idpBehavior{claims: map[string]any{"iss": "https://evil.example.com"}},
			wantErr:  "verify id_token",
		},
		{
			name:     "response carries no id_token",
			behavior: idpBehavior{omitIDToken: true},
			wantErr:  "no id_token",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idp := newFakeIdP(t)
			idp.setBehavior(tt.behavior)
			a := newTestAuthenticator(t, idp)

			state, _ := startLogin(t, a)
			user, err := a.Callback(context.Background(), state, "code")

			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Callback: %v", err)
				}
				if user != "user@example.com" {
					t.Fatalf("user = %q, want user@example.com", user)
				}
				return
			}
			if err == nil {
				t.Fatalf("Callback accepted the token, user = %q", user)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %q, want it to contain %q", err, tt.wantErr)
			}
			if user != "" {
				t.Fatalf("a rejected callback must not return a user, got %q", user)
			}
		})
	}
}

func TestCallbackTokenEndpointError(t *testing.T) {
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			base := "http://" + r.Host
			_ = json.NewEncoder(w).Encode(map[string]string{
				"issuer":                 base,
				"authorization_endpoint": base + "/authorize",
				"token_endpoint":         base + "/token",
				"jwks_uri":               base + "/jwks",
			})
		case "/token":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer failing.Close()

	a, err := NewOIDC(context.Background(), failing.URL, testClientID, "secret")
	if err != nil {
		t.Fatalf("NewOIDC: %v", err)
	}
	state, _ := startLogin(t, a)

	if _, err := a.Callback(context.Background(), state, "bad-code"); err == nil ||
		!strings.Contains(err.Error(), "token exchange") {
		t.Fatalf("error = %v, want token exchange failure", err)
	}
}

func TestCallbackIdentityResolution(t *testing.T) {
	tests := []struct {
		name   string
		claims map[string]any
		want   string
	}{
		{
			name:   "email wins over sub",
			claims: map[string]any{"email": "a@example.com", "sub": "sub-a"},
			want:   "a@example.com",
		},
		{
			name:   "empty email falls back to sub",
			claims: map[string]any{"email": "", "sub": "sub-b"},
			want:   "sub-b",
		},
		{
			name:   "absent email falls back to sub",
			claims: map[string]any{"email": nil, "sub": "sub-c"},
			want:   "sub-c",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idp := newFakeIdP(t)
			idp.setBehavior(idpBehavior{claims: tt.claims})
			a := newTestAuthenticator(t, idp)

			state, _ := startLogin(t, a)
			got, err := a.Callback(context.Background(), state, "code")
			if err != nil {
				t.Fatalf("Callback: %v", err)
			}
			if got != tt.want {
				t.Fatalf("user = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCallbackAllowedUser(t *testing.T) {
	tests := []struct {
		name        string
		allowedUser string
		claims      map[string]any
		wantAllowed bool
	}{
		{
			name:        "no restriction admits any account",
			allowedUser: "",
			claims:      map[string]any{"email": "anyone@example.com", "sub": "s1"},
			wantAllowed: true,
		},
		{
			name:        "matches email",
			allowedUser: "owner@example.com",
			claims:      map[string]any{"email": "owner@example.com", "sub": "s1"},
			wantAllowed: true,
		},
		{
			name:        "matches sub even when email is present",
			allowedUser: "s1",
			claims:      map[string]any{"email": "owner@example.com", "sub": "s1"},
			wantAllowed: true,
		},
		{
			name:        "matches sub when there is no email",
			allowedUser: "s1",
			claims:      map[string]any{"email": "", "sub": "s1"},
			wantAllowed: true,
		},
		{
			name:        "rejects a different email",
			allowedUser: "owner@example.com",
			claims:      map[string]any{"email": "intruder@example.com", "sub": "s2"},
		},
		{
			name:        "rejects when neither email nor sub match",
			allowedUser: "owner@example.com",
			claims:      map[string]any{"email": "", "sub": "s2"},
		},
		{
			// Matching is exact: a case or whitespace variation is a different
			// identity and must not be admitted.
			name:        "rejects a case variation of the email",
			allowedUser: "owner@example.com",
			claims:      map[string]any{"email": "Owner@Example.com", "sub": "s2"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idp := newFakeIdP(t)
			idp.setBehavior(idpBehavior{claims: tt.claims})
			a := newTestAuthenticator(t, idp)
			a.SetAllowedUser(tt.allowedUser)

			state, _ := startLogin(t, a)
			user, err := a.Callback(context.Background(), state, "code")

			if tt.wantAllowed {
				if err != nil {
					t.Fatalf("Callback: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Callback admitted %q", user)
			}
			if !strings.Contains(err.Error(), "not allowed") {
				t.Fatalf("error = %q, want a not-allowed rejection", err)
			}
			if user != "" {
				t.Fatalf("a rejected user must not be returned, got %q", user)
			}
		})
	}
}

func TestCallbackStateIsSingleUse(t *testing.T) {
	idp := newFakeIdP(t)
	a := newTestAuthenticator(t, idp)

	state, _ := startLogin(t, a)
	if _, err := a.Callback(context.Background(), state, "code"); err != nil {
		t.Fatalf("first Callback: %v", err)
	}

	_, err := a.Callback(context.Background(), state, "code")
	if err == nil || !strings.Contains(err.Error(), "invalid or expired state") {
		t.Fatalf("replayed state error = %v, want invalid or expired state", err)
	}
}

// A failed exchange must still burn the state, otherwise an attacker could
// retry the same authorization response until a forged token slips through.
func TestCallbackFailureConsumesState(t *testing.T) {
	idp := newFakeIdP(t)
	idp.setBehavior(idpBehavior{signWith: attackerKey()})
	a := newTestAuthenticator(t, idp)

	state, _ := startLogin(t, a)
	if _, err := a.Callback(context.Background(), state, "code"); err == nil {
		t.Fatal("expected the forged token to be rejected")
	}

	idp.setBehavior(idpBehavior{})
	_, err := a.Callback(context.Background(), state, "code")
	if err == nil || !strings.Contains(err.Error(), "invalid or expired state") {
		t.Fatalf("retry after failure error = %v, want invalid or expired state", err)
	}
}

func TestCallbackRejectsUnknownState(t *testing.T) {
	a := newTestAuthenticator(t, newFakeIdP(t))

	for _, state := range []string{"", "never-issued"} {
		_, err := a.Callback(context.Background(), state, "code")
		if err == nil || !strings.Contains(err.Error(), "invalid or expired state") {
			t.Fatalf("state %q: error = %v, want invalid or expired state", state, err)
		}
	}
}

func TestCallbackRejectsExpiredState(t *testing.T) {
	idp := newFakeIdP(t)
	a := newTestAuthenticator(t, idp)

	state, _ := startLogin(t, a)
	backdateState(a, state, stateMaxAge+time.Second)

	_, err := a.Callback(context.Background(), state, "code")
	if err == nil || !strings.Contains(err.Error(), "state expired") {
		t.Fatalf("error = %v, want state expired", err)
	}
	if idp.lastTokenForm() != nil {
		t.Fatal("an expired state must be rejected before contacting the token endpoint")
	}

	a.mu.Lock()
	_, stillStored := a.states[state]
	a.mu.Unlock()
	if stillStored {
		t.Fatal("expected the expired state to be removed on use")
	}
}

func TestCallbackAcceptsStateJustInsideMaxAge(t *testing.T) {
	a := newTestAuthenticator(t, newFakeIdP(t))

	state, _ := startLogin(t, a)
	backdateState(a, state, stateMaxAge-time.Minute)

	if _, err := a.Callback(context.Background(), state, "code"); err != nil {
		t.Fatalf("Callback: %v", err)
	}
}

func TestAuthURLSweepsExpiredStates(t *testing.T) {
	a := newTestAuthenticator(t, newFakeIdP(t))

	stale, _ := startLogin(t, a)
	backdateState(a, stale, stateMaxAge+time.Minute)
	fresh, _ := startLogin(t, a)

	// Starting another login is what triggers the sweep.
	trigger, _ := startLogin(t, a)

	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.states[stale]; ok {
		t.Fatal("expected the expired state to be swept")
	}
	for _, state := range []string{fresh, trigger} {
		if _, ok := a.states[state]; !ok {
			t.Fatalf("live state %q was swept", state)
		}
	}
}

func TestCleanExpiredStates(t *testing.T) {
	a := &OIDCAuthenticator{states: map[string]stateEntry{
		"expired": {createdAt: time.Now().Add(-stateMaxAge - time.Second)},
		"fresh":   {createdAt: time.Now().Add(-time.Minute)},
	}}

	a.cleanExpiredStates()

	if _, ok := a.states["expired"]; ok {
		t.Fatal("expected the expired state to be removed")
	}
	if _, ok := a.states["fresh"]; !ok {
		t.Fatal("expected the fresh state to be kept")
	}
}

func backdateState(a *OIDCAuthenticator, state string, age time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()

	entry := a.states[state]
	entry.createdAt = time.Now().Add(-age)
	a.states[state] = entry
}
