package httpc

import (
	"context"
	"net/http"
	"testing"
)

func TestValidateRequestURL(t *testing.T) {
	tests := []struct {
		name         string
		rawURL       string
		allowPrivate bool
		wantErr      bool
	}{
		{name: "public ipv4", rawURL: "http://93.184.216.34/feed.xml", wantErr: false},
		{name: "public ipv6", rawURL: "https://[2001:4860:4860::8888]/feed.xml", wantErr: false},
		{name: "loopback blocked", rawURL: "http://127.0.0.1/feed.xml", wantErr: true},
		{name: "localhost blocked", rawURL: "http://localhost/feed.xml", wantErr: true},
		{name: "private blocked", rawURL: "http://10.0.0.8/feed.xml", wantErr: true},
		{name: "unsupported scheme", rawURL: "file:///tmp/a", wantErr: true},
		{name: "allow private", rawURL: "http://127.0.0.1/feed.xml", allowPrivate: true, wantErr: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateRequestURL(context.Background(), tt.rawURL, tt.allowPrivate)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidateRequestURL() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestRedirectValidatorBlocksPrivateTargets(t *testing.T) {
	t.Run("block private target", func(t *testing.T) {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://127.0.0.1/feed.xml", nil)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}

		if err := redirectValidator(false)(req, nil); err == nil {
			t.Fatal("expected private redirect target to be blocked")
		}
	})

	t.Run("allow private target", func(t *testing.T) {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://127.0.0.1/feed.xml", nil)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}

		if err := redirectValidator(true)(req, nil); err != nil {
			t.Fatalf("expected private redirect target to be allowed, got %v", err)
		}
	})
}

func TestValidateDialAddressBlocksPrivateHost(t *testing.T) {
	tests := []struct {
		name         string
		address      string
		allowPrivate bool
		wantErr      bool
	}{
		{name: "ipv4 loopback", address: "127.0.0.1:8080", wantErr: true},
		{name: "ipv6 loopback", address: "[::1]:8080", wantErr: true},
		{name: "ipv4 private", address: "10.0.0.8:8080", wantErr: true},
		{name: "ipv4 mapped loopback", address: "[::ffff:127.0.0.1]:8080", wantErr: true},
		{name: "ipv4 mapped private", address: "[::ffff:10.0.0.8]:8080", wantErr: true},
		{name: "public ipv4", address: "93.184.216.34:443", wantErr: false},
		{name: "public ipv6", address: "[2606:4700::1]:443", wantErr: false},
		{name: "allow private ipv4 loopback", address: "127.0.0.1:8080", allowPrivate: true, wantErr: false},
		{name: "allow private ipv6 loopback", address: "[::1]:8080", allowPrivate: true, wantErr: false},
		{name: "allow private ipv4", address: "10.0.0.8:8080", allowPrivate: true, wantErr: false},
		{name: "allow private ipv4 mapped loopback", address: "[::ffff:127.0.0.1]:8080", allowPrivate: true, wantErr: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateDialAddress(tt.address, tt.allowPrivate)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateDialAddress() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestValidateRequestURLBlocksSpecialAddresses(t *testing.T) {
	tests := []struct {
		name    string
		rawURL  string
		wantErr bool
	}{
		{name: "cloud metadata ipv4", rawURL: "http://169.254.169.254/latest/meta-data/", wantErr: true},
		{name: "cloud metadata with credentials in url", rawURL: "http://user:pass@169.254.169.254/", wantErr: true},
		{name: "cloud metadata ipv6", rawURL: "http://[fd00:ec2::254]/latest/meta-data/", wantErr: true},
		{name: "ipv4-mapped metadata", rawURL: "http://[::ffff:169.254.169.254]/", wantErr: true},
		{name: "link-local ipv6", rawURL: "http://[fe80::1]/", wantErr: true},
		{name: "unspecified ipv4", rawURL: "http://0.0.0.0/", wantErr: true},
		{name: "unspecified ipv4 with port", rawURL: "http://0.0.0.0:8080/", wantErr: true},
		{name: "unspecified ipv6", rawURL: "http://[::]/", wantErr: true},
		{name: "multicast ipv4", rawURL: "http://224.0.0.1/", wantErr: true},
		{name: "link-local multicast ipv6", rawURL: "http://[ff02::1]/", wantErr: true},
		{name: "ipv6 loopback", rawURL: "http://[::1]/", wantErr: true},
		{name: "private 172.16/12", rawURL: "http://172.16.0.1/", wantErr: true},
		{name: "private 192.168/16", rawURL: "http://192.168.1.1/", wantErr: true},
		{name: "unique-local ipv6", rawURL: "http://[fc00::1]/", wantErr: true},
		{name: "localhost in capitals", rawURL: "http://LOCALHOST/feed", wantErr: true},
		{name: "loopback with https and port", rawURL: "https://127.0.0.1:8443/feed", wantErr: true},
		{name: "uppercase scheme on a blocked host", rawURL: "HTTP://127.0.0.1/feed", wantErr: true},
		{name: "uppercase scheme on a public host", rawURL: "HTTPS://93.184.216.34/feed.xml", wantErr: false},
		{name: "surrounding whitespace on a public host", rawURL: "  http://93.184.216.34/feed.xml \n", wantErr: false},
		{name: "surrounding whitespace on a blocked host", rawURL: "  http://127.0.0.1/ \n", wantErr: true},
		{name: "empty", rawURL: "", wantErr: true},
		{name: "whitespace only", rawURL: "   \t", wantErr: true},
		{name: "missing host", rawURL: "http:///feed.xml", wantErr: true},
		{name: "port without host", rawURL: "http://:8080/feed.xml", wantErr: true},
		{name: "relative path", rawURL: "/feed.xml", wantErr: true},
		{name: "bare filename", rawURL: "feed.xml", wantErr: true},
		{name: "scheme-relative", rawURL: "//93.184.216.34/feed.xml", wantErr: true},
		{name: "ftp", rawURL: "ftp://93.184.216.34/feed.xml", wantErr: true},
		{name: "javascript", rawURL: "javascript:alert(1)", wantErr: true},
		{name: "data", rawURL: "data:text/xml,<rss/>", wantErr: true},
		{name: "gopher", rawURL: "gopher://93.184.216.34/", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateRequestURL(context.Background(), tt.rawURL, false)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidateRequestURL(%q) error = %v, wantErr %v", tt.rawURL, err, tt.wantErr)
			}
		})
	}
}

// Allowing private hosts relaxes the address check only, never the scheme or
// the requirement for a host.
func TestValidateRequestURLAllowPrivateStillChecksShape(t *testing.T) {
	allowed := []string{
		"http://169.254.169.254/",
		"http://0.0.0.0/",
		"http://[::]/",
		"http://224.0.0.1/",
		"http://localhost/feed",
	}
	for _, rawURL := range allowed {
		if err := ValidateRequestURL(context.Background(), rawURL, true); err != nil {
			t.Errorf("ValidateRequestURL(%q, allowPrivate) = %v, want nil", rawURL, err)
		}
	}

	rejected := []string{"", "   ", "file:///etc/passwd", "ftp://127.0.0.1/", "http:///feed", "javascript:alert(1)", "/feed.xml"}
	for _, rawURL := range rejected {
		if err := ValidateRequestURL(context.Background(), rawURL, true); err == nil {
			t.Errorf("ValidateRequestURL(%q, allowPrivate) = nil, want an error", rawURL)
		}
	}
}

func TestValidateDialAddressBlocksSpecialAddresses(t *testing.T) {
	tests := []struct {
		name    string
		address string
		wantErr bool
	}{
		{name: "cloud metadata", address: "169.254.169.254:80", wantErr: true},
		{name: "ipv4-mapped cloud metadata", address: "[::ffff:169.254.169.254]:80", wantErr: true},
		{name: "link-local ipv6", address: "[fe80::1]:80", wantErr: true},
		{name: "ipv6 metadata", address: "[fd00:ec2::254]:80", wantErr: true},
		{name: "unspecified ipv4", address: "0.0.0.0:80", wantErr: true},
		{name: "unspecified ipv6", address: "[::]:80", wantErr: true},
		{name: "multicast ipv4", address: "224.0.0.1:80", wantErr: true},
		{name: "multicast ipv6", address: "[ff02::1]:80", wantErr: true},
		{name: "private 192.168/16", address: "192.168.0.10:443", wantErr: true},
		{name: "missing port", address: "93.184.216.34", wantErr: true},
		{name: "hostname instead of an ip", address: "example.com:80", wantErr: true},
		{name: "empty", address: "", wantErr: true},
		{name: "public", address: "93.184.216.34:80", wantErr: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateDialAddress(tt.address, false)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateDialAddress(%q) error = %v, wantErr %v", tt.address, err, tt.wantErr)
			}
		})
	}
}
