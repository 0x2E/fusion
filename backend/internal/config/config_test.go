package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadParsesCORSAndPrivateFeedSettings(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("FUSION_PASSWORD", "secret")
	t.Setenv("FUSION_CORS_ALLOWED_ORIGINS", " https://app.example.com , , https://admin.example.com/ ")
	t.Setenv("FUSION_TRUSTED_PROXIES", " 10.0.0.1 , 192.168.1.0/24 ")
	t.Setenv("FUSION_ALLOW_PRIVATE_FEEDS", "true")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	if len(cfg.CORSAllowedOrigins) != 2 {
		t.Fatalf("expected 2 allowed origins, got %d", len(cfg.CORSAllowedOrigins))
	}
	if cfg.CORSAllowedOrigins[0] != "https://app.example.com" {
		t.Fatalf("unexpected first origin: %q", cfg.CORSAllowedOrigins[0])
	}
	if cfg.CORSAllowedOrigins[1] != "https://admin.example.com/" {
		t.Fatalf("unexpected second origin: %q", cfg.CORSAllowedOrigins[1])
	}
	if !cfg.AllowPrivateFeeds {
		t.Fatal("expected AllowPrivateFeeds to be true")
	}
	if len(cfg.TrustedProxies) != 2 {
		t.Fatalf("expected 2 trusted proxies, got %d", len(cfg.TrustedProxies))
	}
	if cfg.TrustedProxies[0] != "10.0.0.1" {
		t.Fatalf("unexpected first trusted proxy: %q", cfg.TrustedProxies[0])
	}
	if cfg.TrustedProxies[1] != "192.168.1.0/24" {
		t.Fatalf("unexpected second trusted proxy: %q", cfg.TrustedProxies[1])
	}
}

func TestLoadUsesDefaultPullMaxBackoff(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("FUSION_PASSWORD", "secret")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	if cfg.PullMaxBackoff != 172800 {
		t.Fatalf("expected default PullMaxBackoff to be 172800, got %d", cfg.PullMaxBackoff)
	}
}

func TestLoadFeverUsername(t *testing.T) {
	clearConfigEnv(t)
	t.Run("uses default username", func(t *testing.T) {
		t.Setenv("FUSION_PASSWORD", "secret")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() failed: %v", err)
		}

		if cfg.FeverUsername != "fusion" {
			t.Fatalf("expected default FeverUsername to be %q, got %q", "fusion", cfg.FeverUsername)
		}
	})

	t.Run("uses explicit username", func(t *testing.T) {
		t.Setenv("FUSION_PASSWORD", "secret")
		t.Setenv("FUSION_FEVER_USERNAME", " reader ")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() failed: %v", err)
		}

		if cfg.FeverUsername != "reader" {
			t.Fatalf("expected FeverUsername to be %q, got %q", "reader", cfg.FeverUsername)
		}
	})
}

func TestLoadReadsFusionHost(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("FUSION_PASSWORD", "secret")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if cfg.Host != "" {
		t.Fatalf("expected empty Host by default, got %q", cfg.Host)
	}

	t.Setenv("FUSION_HOST", " 127.0.0.1 ")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if cfg.Host != "127.0.0.1" {
		t.Fatalf("expected Host to be %q, got %q", "127.0.0.1", cfg.Host)
	}
}

func TestLoadParsesKubernetesStyleFusionPort(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("FUSION_PASSWORD", "secret")
	t.Setenv("FUSION_PORT", "tcp://10.43.157.55:8080")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	if cfg.Port != 8080 {
		t.Fatalf("expected Port to be 8080, got %d", cfg.Port)
	}
}

func TestLoadRejectsInvalidFusionPort(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("FUSION_PASSWORD", "secret")
	t.Setenv("FUSION_PORT", "tcp://10.43.157.55")

	_, err := Load()
	if err == nil {
		t.Fatal("expected Load() to fail for invalid FUSION_PORT")
	}
	if !strings.Contains(err.Error(), "invalid FUSION_PORT") {
		t.Fatalf("expected error to mention invalid FUSION_PORT, got %v", err)
	}
}

func TestLoadAuthConfiguration(t *testing.T) {
	clearConfigEnv(t)
	tests := []struct {
		name       string
		password   string
		oidcIssuer string
		allowEmpty string
		wantErr    bool
	}{
		{name: "OIDC issuer without password", oidcIssuer: "https://id.example.com"},
		{name: "whitespace-only OIDC issuer", oidcIssuer: "   ", wantErr: true},
		{name: "neither password nor OIDC", wantErr: true},
		{name: "anonymous mode allowed", allowEmpty: "true"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("FUSION_PASSWORD", tt.password)
			t.Setenv("FUSION_OIDC_ISSUER", tt.oidcIssuer)
			t.Setenv("FUSION_ALLOW_EMPTY_PASSWORD", tt.allowEmpty)

			cfg, err := Load()
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected Load() to fail")
				}
				if !strings.Contains(err.Error(), "FUSION_PASSWORD") || !strings.Contains(err.Error(), "FUSION_OIDC_ISSUER") {
					t.Fatalf("expected error to name both auth options, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() failed: %v", err)
			}
			if cfg.OIDCIssuer != tt.oidcIssuer {
				t.Fatalf("expected OIDCIssuer %q, got %q", tt.oidcIssuer, cfg.OIDCIssuer)
			}
		})
	}
}

func writeSecretFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write secret file: %v", err)
	}
	return path
}

// clearConfigEnv blanks every variable Load consults so a developer's ambient
// environment (e.g. a real FUSION_PASSWORD, DB or PORT) can't change results or
// turn secret tests into conflict errors. Unset and empty are equivalent to Load.
func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"DB", "PASSWORD", "PORT",
		"FUSION_DB_PATH", "FUSION_HOST", "FUSION_PORT",
		"FUSION_PASSWORD", "FUSION_PASSWORD_FILE", "FUSION_ALLOW_EMPTY_PASSWORD",
		"FUSION_FEVER_USERNAME",
		"FUSION_PULL_INTERVAL", "FUSION_PULL_TIMEOUT", "FUSION_PULL_CONCURRENCY", "FUSION_PULL_MAX_BACKOFF",
		"FUSION_LOGIN_RATE_LIMIT", "FUSION_LOGIN_WINDOW", "FUSION_LOGIN_BLOCK",
		"FUSION_OIDC_ISSUER", "FUSION_OIDC_CLIENT_ID", "FUSION_OIDC_CLIENT_SECRET", "FUSION_OIDC_CLIENT_SECRET_FILE",
		"FUSION_OIDC_REDIRECT_URI", "FUSION_OIDC_ALLOWED_USER",
		"FUSION_CORS_ALLOWED_ORIGINS", "FUSION_TRUSTED_PROXIES", "FUSION_ALLOW_PRIVATE_FEEDS",
		"FUSION_LOG_LEVEL", "FUSION_LOG_FORMAT",
	} {
		t.Setenv(name, "")
	}
}

func TestLoadPasswordFromFile(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{name: "no trailing newline", content: "s3cret", want: "s3cret"},
		{name: "LF stripped", content: "s3cret\n", want: "s3cret"},
		{name: "CRLF stripped", content: "s3cret\r\n", want: "s3cret"},
		{name: "only one newline stripped", content: "s3cret\n\n", want: "s3cret\n"},
		{name: "lone trailing CR preserved", content: "s3cret\r", want: "s3cret\r"},
		{name: "surrounding spaces preserved", content: "  s3 cret  \n", want: "  s3 cret  "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearConfigEnv(t)
			t.Setenv("FUSION_PASSWORD_FILE", writeSecretFile(t, tt.content))

			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load() failed: %v", err)
			}
			if cfg.Password != tt.want {
				t.Fatalf("expected Password %q, got %q", tt.want, cfg.Password)
			}
		})
	}
}

func TestLoadPasswordFileConflicts(t *testing.T) {
	for _, envName := range []string{"FUSION_PASSWORD", "PASSWORD"} {
		t.Run(envName, func(t *testing.T) {
			clearConfigEnv(t)
			t.Setenv(envName, "from-env")
			t.Setenv("FUSION_PASSWORD_FILE", writeSecretFile(t, "from-file\n"))

			_, err := Load()
			if err == nil {
				t.Fatal("expected Load() to fail when both the variable and its _FILE are set")
			}
			// Prefix match: "PASSWORD" alone is a substring of FUSION_PASSWORD_FILE.
			if want := envName + " and FUSION_PASSWORD_FILE are both set"; !strings.HasPrefix(err.Error(), want) {
				t.Fatalf("expected error to start with %q, got %v", want, err)
			}
		})
	}
}

func TestLoadPasswordFileUnreadable(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("FUSION_PASSWORD_FILE", filepath.Join(t.TempDir(), "missing"))

	_, err := Load()
	if err == nil {
		t.Fatal("expected Load() to fail for a missing password file")
	}
	if !strings.Contains(err.Error(), "FUSION_PASSWORD_FILE") || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected error to name FUSION_PASSWORD_FILE and wrap the read error, got %v", err)
	}
}

func TestLoadPasswordFileBlankIsRejected(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{name: "empty", content: ""},
		{name: "LF only", content: "\n"},
		{name: "CRLF only", content: "\r\n"},
		{name: "blank lines", content: "\n\n"},
		{name: "spaces only", content: "   \n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearConfigEnv(t)
			// A blank secret file must not degrade into anonymous mode.
			t.Setenv("FUSION_ALLOW_EMPTY_PASSWORD", "true")
			t.Setenv("FUSION_PASSWORD_FILE", writeSecretFile(t, tt.content))

			_, err := Load()
			if err == nil {
				t.Fatal("expected Load() to fail for a blank password file")
			}
			if !strings.Contains(err.Error(), "FUSION_PASSWORD_FILE") {
				t.Fatalf("expected error to name FUSION_PASSWORD_FILE, got %v", err)
			}
		})
	}
}

func TestLoadOIDCClientSecretFromFile(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("FUSION_PASSWORD", "secret")
	t.Setenv("FUSION_OIDC_CLIENT_SECRET_FILE", writeSecretFile(t, "oidc-secret\r\n"))

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if cfg.OIDCClientSecret != "oidc-secret" {
		t.Fatalf("expected OIDCClientSecret %q, got %q", "oidc-secret", cfg.OIDCClientSecret)
	}
}

func TestLoadOIDCClientSecretFileConflict(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("FUSION_PASSWORD", "secret")
	t.Setenv("FUSION_OIDC_CLIENT_SECRET", "from-env")
	t.Setenv("FUSION_OIDC_CLIENT_SECRET_FILE", writeSecretFile(t, "from-file"))

	_, err := Load()
	if err == nil {
		t.Fatal("expected Load() to fail when both the variable and its _FILE are set")
	}
	if want := "FUSION_OIDC_CLIENT_SECRET and FUSION_OIDC_CLIENT_SECRET_FILE are both set"; !strings.HasPrefix(err.Error(), want) {
		t.Fatalf("expected error to start with %q, got %v", want, err)
	}
}
