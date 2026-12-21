package httpc

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewClientBlocksPrivateDialTargets(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	port := server.Listener.Addr().(*net.TCPAddr).Port
	targets := []struct {
		name string
		url  string
	}{
		{name: "localhost", url: fmt.Sprintf("http://localhost:%d/feed.xml", port)},
		{name: "loopback ip", url: fmt.Sprintf("http://127.0.0.1:%d/feed.xml", port)},
	}

	client, err := NewClient(time.Second, "", false)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	for _, tt := range targets {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, tt.url, nil)
			if err != nil {
				t.Fatalf("new request: %v", err)
			}

			if _, err := client.Do(req); err == nil {
				t.Fatal("expected private dial target to be blocked")
			}
		})
	}

	if got := hits.Load(); got != 0 {
		t.Fatalf("expected no requests to reach the server, got %d", got)
	}
}

// TestClientBlocksDNSRebinding guards the SSRF check against a time-of-check /
// time-of-use gap: a hostname may resolve to a public IP when the URL is
// validated, then to loopback when the connection is dialed. The check must
// therefore apply to the resolved dial target, not only to the hostname before
// dialing.
func TestClientBlocksDNSRebinding(t *testing.T) {
	var rebound atomic.Bool
	dnsAddr, aQueries := startRebindingDNS(t, &rebound)

	// Swapping net.DefaultResolver is process-wide, which is safe here only
	// because this package has no t.Parallel tests. Both validatePublicHost and
	// net.Dialer resolve through net.DefaultResolver, so no production seam is
	// needed.
	originalResolver := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			// Pass originalResolver explicitly so an async sibling lookup
			// goroutine (e.g. AAAA) finishing after the test returns does not
			// race with t.Cleanup restoring net.DefaultResolver.
			d := net.Dialer{Resolver: originalResolver}
			return d.DialContext(ctx, network, dnsAddr)
		},
	}
	t.Cleanup(func() { net.DefaultResolver = originalResolver })

	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		hits.Add(1)
	}))
	defer server.Close()

	// The client key is distinct from other tests because clients are pooled.
	client, err := NewClient(300*time.Millisecond, "", false)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	// A trailing dot keeps the name absolute so no search domain is appended.
	target := fmt.Sprintf("http://rebind.test.:%d/feed.xml", server.Listener.Addr().(*net.TCPAddr).Port)
	if err := ValidateRequestURL(context.Background(), target, false); err != nil {
		t.Fatalf("expected the first resolution to look public, got %v", err)
	}

	// Flip the DNS answer to loopback right after validation passes, so the
	// dialer's own resolution lands on a private IP.
	rebound.Store(true)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := client.Do(req)
	if resp != nil {
		resp.Body.Close()
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("rebound request reached the server %d times", got)
	}
	if err == nil || !strings.Contains(err.Error(), "private host is not allowed") {
		t.Fatalf("expected private host rejection on rebound dial, got %v", err)
	}
	if got := aQueries.Load(); got < 2 {
		t.Fatalf("expected validation and dial resolutions to use the fake DNS server, got %d A queries", got)
	}
}

// startRebindingDNS serves A queries from loopback: it answers with a public
// TEST-NET-1 address while rebound is false, and with loopback once rebound is
// true, modelling DNS rebinding. AAAA and other queries get an empty NOERROR
// answer so the resolver neither falls back nor retries. It returns the server
// address and an A query counter.
func startRebindingDNS(t *testing.T, rebound *atomic.Bool) (string, *atomic.Int32) {
	t.Helper()

	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	var aQueries atomic.Int32
	go func() {
		buf := make([]byte, 512)
		for {
			n, peer, err := conn.ReadFrom(buf)
			if err != nil {
				return // listener closed by cleanup
			}
			query := buf[:n]

			i := 12
			for i < len(query) && query[i] != 0 {
				i += int(query[i]) + 1
			}
			if i+5 > len(query) {
				continue
			}

			reply := make([]byte, i+5, i+21) // header, question, one A record
			copy(reply, query[:i+5])
			reply[2] |= 0x80                               // QR: this is a response
			reply[3] = 0x80                                // RA, RCODE=NOERROR
			if binary.BigEndian.Uint16(query[i+1:]) == 1 { // QTYPE A
				aQueries.Add(1)
				answer := net.IPv4(192, 0, 2, 10).To4() // TEST-NET-1
				if rebound.Load() {
					answer = net.IPv4(127, 0, 0, 1).To4()
				}
				binary.BigEndian.PutUint16(reply[6:], 1)                        // ANCOUNT
				reply = append(reply, 0xC0, 0x0C, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4) // name ptr, TYPE A, CLASS IN, TTL 0, RDLENGTH 4
				reply = append(reply, answer...)
			}
			_, _ = conn.WriteTo(reply, peer)
		}
	}()

	return conn.LocalAddr().String(), &aQueries
}

// A plain-HTTP proxy receives the request in absolute form, so the target host
// need not exist: reaching the proxy proves the transport was routed through it.
func TestNewClientRoutesThroughProxy(t *testing.T) {
	var gotTarget atomic.Value
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTarget.Store(r.URL.String())
		_, _ = fmt.Fprint(w, "served-by-proxy")
	}))
	defer proxy.Close()

	client, err := NewClient(2*time.Second, proxy.URL, true)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	resp, err := client.Get("http://feeds.invalid/rss.xml")
	if err != nil {
		t.Fatalf("request through proxy: %v", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if string(body) != "served-by-proxy" {
		t.Fatalf("body = %q, want it served by the proxy", body)
	}
	if got := gotTarget.Load(); got != "http://feeds.invalid/rss.xml" {
		t.Fatalf("proxy saw target %v, want the absolute request URL", got)
	}
}

// The dial guard applies to the proxy hop as well, so a loopback proxy cannot
// be used to reach internal services when private addresses are not allowed.
func TestNewClientBlocksPrivateProxy(t *testing.T) {
	var hits atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		hits.Add(1)
	}))
	defer proxy.Close()

	client, err := NewClient(2*time.Second, proxy.URL, false)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if resp, err := client.Get("http://93.184.216.34/feed.xml"); err == nil {
		resp.Body.Close()
		t.Fatal("expected the loopback proxy to be blocked")
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("the blocked proxy was contacted %d times", got)
	}
}

func TestNewClientRejectsInvalidProxyURL(t *testing.T) {
	for _, proxyURL := range []string{"http://[::1", "http://proxy host:8080", "%zz", "http://proxy:port"} {
		t.Run(proxyURL, func(t *testing.T) {
			client, err := NewClient(time.Second, proxyURL, true)
			if err == nil {
				t.Fatalf("NewClient(%q) = %v, want an error", proxyURL, client)
			}
			if client != nil {
				t.Fatalf("NewClient(%q) returned a client alongside the error", proxyURL)
			}
		})
	}
}

// Clients are pooled by (timeout, proxy, allowPrivate) to keep connections warm,
// so each differing setting must yield its own client or one feed's proxy and
// SSRF policy would leak onto another's.
func TestNewClientReusesClientsPerConfiguration(t *testing.T) {
	a, err := NewClient(1234*time.Millisecond, "", true)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	b, err := NewClient(1234*time.Millisecond, "", true)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if a != b {
		t.Fatal("expected identical configurations to share one client")
	}

	for name, args := range map[string]struct {
		timeout      time.Duration
		proxy        string
		allowPrivate bool
	}{
		"different timeout":      {1235 * time.Millisecond, "", true},
		"different private flag": {1234 * time.Millisecond, "", false},
		"different proxy":        {1234 * time.Millisecond, "http://proxy.invalid:3128", true},
	} {
		other, err := NewClient(args.timeout, args.proxy, args.allowPrivate)
		if err != nil {
			t.Fatalf("%s: new client: %v", name, err)
		}
		if other == a {
			t.Fatalf("%s: expected a distinct client", name)
		}
	}
}

// NewClient must wire the redirect guard with its own allowPrivate flag.
func TestNewClientRedirectPolicyFollowsAllowPrivate(t *testing.T) {
	to := func(target string) *http.Request {
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		return req
	}

	strict, err := NewClient(1111*time.Millisecond, "", false)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	lenient, err := NewClient(1111*time.Millisecond, "", true)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	for _, target := range []string{
		"http://127.0.0.1/admin",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.5/",
		"http://[::1]/",
		"http://localhost/",
		"file:///etc/passwd",
	} {
		if err := strict.CheckRedirect(to(target), nil); err == nil {
			t.Errorf("strict client followed a redirect to %s", target)
		}
	}
	if err := strict.CheckRedirect(to("https://93.184.216.34/feed.xml"), nil); err != nil {
		t.Errorf("strict client refused a public redirect: %v", err)
	}

	if err := lenient.CheckRedirect(to("http://127.0.0.1/feed.xml"), nil); err != nil {
		t.Errorf("lenient client refused a private redirect: %v", err)
	}
	// A non-HTTP scheme is refused even when private hosts are allowed.
	for _, target := range []string{"file:///etc/passwd", "ftp://example.com/feed", "gopher://example.com/"} {
		if err := lenient.CheckRedirect(to(target), nil); err == nil {
			t.Errorf("lenient client followed a redirect to %s", target)
		}
	}
}

func TestNewClientFollowsAndBlocksRedirectsEndToEnd(t *testing.T) {
	var fileTargetHits, finalHits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/final", http.StatusFound)
	})
	mux.HandleFunc("/final", func(w http.ResponseWriter, r *http.Request) {
		finalHits.Add(1)
		_, _ = fmt.Fprint(w, "final")
	})
	mux.HandleFunc("/to-file", func(w http.ResponseWriter, r *http.Request) {
		fileTargetHits.Add(1)
		w.Header().Set("Location", "file:///etc/passwd")
		w.WriteHeader(http.StatusFound)
	})
	var loopHits atomic.Int32
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		loopHits.Add(1)
		http.Redirect(w, r, "/loop", http.StatusFound)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client, err := NewClient(2*time.Second, "", true)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	t.Run("follows a permitted redirect", func(t *testing.T) {
		resp, err := client.Get(server.URL + "/start")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if string(body) != "final" || finalHits.Load() != 1 {
			t.Fatalf("body = %q, final hits = %d, want the redirect target served once", body, finalHits.Load())
		}
	})

	t.Run("refuses a redirect to a file URL", func(t *testing.T) {
		resp, err := client.Get(server.URL + "/to-file")
		if resp != nil {
			resp.Body.Close()
		}
		if err == nil {
			t.Fatal("expected the file:// redirect to be refused")
		}
		if !strings.Contains(err.Error(), "unsupported url scheme") {
			t.Fatalf("error = %v, want the scheme rejection", err)
		}
	})

	t.Run("stops redirect loops after 10 hops", func(t *testing.T) {
		resp, err := client.Get(server.URL + "/loop")
		if resp != nil {
			resp.Body.Close()
		}
		if err == nil {
			t.Fatal("expected redirect loop to be stopped")
		}
		if !strings.Contains(err.Error(), "stopped after 10 redirects") {
			t.Fatalf("error = %v, want redirect limit error", err)
		}
		if got := loopHits.Load(); got != maxRedirects {
			t.Fatalf("loop hits = %d, want %d", got, maxRedirects)
		}
	})
}

func gzipRepeated(t *testing.T, b byte, n int64) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		t.Fatalf("gzip writer: %v", err)
	}
	if _, err := io.CopyN(zw, repeatReader(b), n); err != nil {
		t.Fatalf("write gzip: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return buf.Bytes()
}

type repeatReader byte

func (r repeatReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(r)
	}
	return len(p), nil
}

func getBody(t *testing.T, handler http.HandlerFunc) (int64, error) {
	t.Helper()
	server := httptest.NewServer(handler)
	defer server.Close()

	client, err := NewClient(10*time.Second, "", true)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	resp, err := client.Get(server.URL)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return io.Copy(io.Discard, resp.Body)
}

// TestNewClientLimitsDecompressedBody guards against gzip bombs: the cap must
// apply to decoded bytes, not the much smaller compressed transfer.
func TestNewClientLimitsDecompressedBody(t *testing.T) {
	payload := gzipRepeated(t, 'A', 4*MaxResponseBodyBytes)
	if int64(len(payload)) >= MaxResponseBodyBytes {
		t.Fatalf("compressed payload unexpectedly large: %d", len(payload))
	}

	n, err := getBody(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(payload)
	})
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("expected ErrResponseTooLarge, got %v", err)
	}
	if n != MaxResponseBodyBytes {
		t.Fatalf("expected to read exactly the limit before failing, read %d", n)
	}
}

func TestNewClientAllowsBodyAtLimit(t *testing.T) {
	payload := gzipRepeated(t, 'A', MaxResponseBodyBytes)

	n, err := getBody(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(payload)
	})
	if err != nil {
		t.Fatalf("expected body at the limit to be accepted, got %v", err)
	}
	if n != MaxResponseBodyBytes {
		t.Fatalf("expected %d bytes, read %d", MaxResponseBodyBytes, n)
	}
}

func TestNewClientRejectsOversizedContentLength(t *testing.T) {
	_, err := getBody(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.FormatInt(MaxResponseBodyBytes+1, 10))
		_, _ = io.CopyN(w, repeatReader('A'), MaxResponseBodyBytes+1)
	})
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("expected ErrResponseTooLarge, got %v", err)
	}
}
