package pull

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/0x2E/fusion/internal/model"
	"github.com/0x2E/fusion/internal/pkg/httpc"
	"github.com/mmcdole/gofeed"
)

func TestFetchAndParseSendsConditionalHeadersAndHandles304(t *testing.T) {
	var gotIfNoneMatch string
	var gotIfModifiedSince string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotIfNoneMatch = r.Header.Get("If-None-Match")
		gotIfModifiedSince = r.Header.Get("If-Modified-Since")
		w.Header().Set("ETag", `"next-etag"`)
		w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
		w.WriteHeader(http.StatusNotModified)
	}))
	defer server.Close()

	feed := &model.Feed{
		Link: server.URL,
		FetchState: model.FeedFetchState{
			ETag:         `"prev-etag"`,
			LastModified: "Mon, 01 Jan 2006 15:04:05 GMT",
		},
	}

	result, err := FetchAndParse(context.Background(), feed, 5*time.Second, true)
	if err != nil {
		t.Fatalf("FetchAndParse() failed: %v", err)
	}

	if gotIfNoneMatch != `"prev-etag"` {
		t.Fatalf("expected If-None-Match header set, got %q", gotIfNoneMatch)
	}
	if gotIfModifiedSince != "Mon, 01 Jan 2006 15:04:05 GMT" {
		t.Fatalf("expected If-Modified-Since header set, got %q", gotIfModifiedSince)
	}
	if !result.NotModified {
		t.Fatalf("expected NotModified=true, got false")
	}
	if result.HTTPStatus != http.StatusNotModified {
		t.Fatalf("expected status 304, got %d", result.HTTPStatus)
	}
}

func TestFetchAndParseParsesCacheMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		w.Header().Set("Cache-Control", "public, max-age=600")
		w.Header().Set("Expires", time.Unix(1700000600, 0).UTC().Format(http.TimeFormat))
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Demo</title><link>https://example.com</link>
<item><guid>g1</guid><title>Item</title><link>https://example.com/1</link></item>
</channel></rss>`))
	}))
	defer server.Close()

	feed := &model.Feed{Link: server.URL}
	result, err := FetchAndParse(context.Background(), feed, 5*time.Second, true)
	if err != nil {
		t.Fatalf("FetchAndParse() failed: %v", err)
	}

	if result.NotModified {
		t.Fatal("expected NotModified=false for 200 response")
	}
	if result.HTTPStatus != http.StatusOK {
		t.Fatalf("expected status 200, got %d", result.HTTPStatus)
	}
	if result.CacheControl != "public, max-age=600" {
		t.Fatalf("expected cache-control metadata, got %q", result.CacheControl)
	}
	if result.ExpiresAt != 1700000600 {
		t.Fatalf("expected expires_at=1700000600, got %d", result.ExpiresAt)
	}
	if len(result.Items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(result.Items))
	}
}

func TestMapItemFallbackGUIDWhenMissingGUIDAndLink(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	item := &gofeed.Item{
		Title:           "Example",
		Description:     "Body",
		PublishedParsed: &now,
	}

	parsed := mapItem(item, nil)

	if !strings.HasPrefix(parsed.GUID, "generated:") {
		t.Fatalf("expected generated GUID, got %q", parsed.GUID)
	}
	if parsed.Link != "" {
		t.Fatalf("expected empty link, got %q", parsed.Link)
	}
}

func TestMapItemUsesNormalizedLinkAsGUIDFallback(t *testing.T) {
	baseURL, err := url.Parse("https://example.com")
	if err != nil {
		t.Fatalf("parse base URL: %v", err)
	}

	item := &gofeed.Item{Link: "/news/1"}
	parsed := mapItem(item, baseURL)

	if parsed.Link != "https://example.com/news/1" {
		t.Fatalf("expected absolute link, got %q", parsed.Link)
	}
	if parsed.GUID != parsed.Link {
		t.Fatalf("expected GUID fallback to normalized link, got guid=%q link=%q", parsed.GUID, parsed.Link)
	}
}

func TestMapItemDoesNotUseBaseURLWhenLinkIsMissing(t *testing.T) {
	baseURL, err := url.Parse("https://example.com/news")
	if err != nil {
		t.Fatalf("parse base URL: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	item := &gofeed.Item{
		Title:           "No link post",
		Description:     "content",
		PublishedParsed: &now,
	}

	parsed := mapItem(item, baseURL)

	if parsed.Link != "" {
		t.Fatalf("expected empty link when source link is missing, got %q", parsed.Link)
	}
	if !strings.HasPrefix(parsed.GUID, "generated:") {
		t.Fatalf("expected generated GUID, got %q", parsed.GUID)
	}
}

func TestFallbackGUIDIgnoresSyntheticPubDate(t *testing.T) {
	g1 := fallbackGUID("same title", "same content", 1700000000, false)
	g2 := fallbackGUID("same title", "same content", 1800000000, false)

	if g1 != g2 {
		t.Fatalf("expected stable GUID without source pub date, got %q and %q", g1, g2)
	}
}

func TestFallbackGUIDUsesSourcePubDateWhenProvided(t *testing.T) {
	g1 := fallbackGUID("same title", "same content", 1700000000, true)
	g2 := fallbackGUID("same title", "same content", 1800000000, true)

	if g1 == g2 {
		t.Fatalf("expected different GUID when source pub date differs, got %q", g1)
	}
}
func TestNormalizeTitle(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		// #97: one more strict decode of what gofeed produced
		{name: "entity decoded once", raw: "Belief =&gt; Actions =&gt; Results", want: "Belief => Actions => Results"},
		{name: "named and numeric entities", raw: "A &amp; B &#8212; C &quot;D&quot;", want: `A & B — C "D"`},
		{name: "double-escaped entity peels one layer", raw: "&amp;gt;", want: "&gt;"},
		{name: "entity before text", raw: "&mdash; summary", want: "— summary"},

		// plain text with ampersands and angle brackets must stay literal
		{name: "angle bracket text untouched", raw: "std::vector<int> primer", want: "std::vector<int> primer"},
		{name: "generic type text untouched", raw: "Vec<T> and Option<T>", want: "Vec<T> and Option<T>"},
		{name: "tight brackets untouched", raw: "why a<b>c is unstable", want: "why a<b>c is unstable"},
		{name: "unclosed tag-like text untouched", raw: "read the <article", want: "read the <article"},
		{name: "comment-like text untouched", raw: "why <!-- matters", want: "why <!-- matters"},
		{name: "math comparisons untouched", raw: "score < 3, I <3 code, a<=b", want: "score < 3, I <3 code, a<=b"},
		{name: "bare ampersand words untouched", raw: "AT&T, Barnes & Noble, R&D", want: "AT&T, Barnes & Noble, R&D"},

		// HTML5 legacy no-semicolon references must never fire
		{name: "legacy micro prefix stays literal", raw: "kernels &microkernels", want: "kernels &microkernels"},
		{name: "legacy copy prefix stays literal", raw: "GPL &copyleft", want: "GPL &copyleft"},
		{name: "legacy para prefix stays literal", raw: "functions &parameters", want: "functions &parameters"},
		{name: "legacy sect prefix stays literal", raw: "see &section 3", want: "see &section 3"},
		{name: "legacy not prefix stays literal", raw: "all or &nothing", want: "all or &nothing"},
		{name: "no semicolon stays literal", raw: "&copy 2026, &#61", want: "&copy 2026, &#61"},
		{name: "ampersand without candidate stays literal", raw: "a & b; c", want: "a & b; c"},

		// tag-like input is not stripped: single-layer markup keeps showing as
		// characters, exactly like it did before this normalization existed
		{name: "single-layer markup untouched", raw: "Hello<br>World", want: "Hello<br>World"},
		{name: "script-like text untouched", raw: "Hello <script>alert(1)</script>", want: "Hello <script>alert(1)</script>"},

		{name: "ascii whitespace trimmed", raw: "  trimmed  ", want: "trimmed"},
		{name: "nbsp preserved at edges", raw: "&nbsp;Hello&nbsp;", want: "\u00a0Hello\u00a0"},
		{name: "nbsp only", raw: "&nbsp;", want: "\u00a0"},
		{name: "ensp emsp preserved", raw: "&ensp;x&emsp;", want: "\u2002x\u2003"},
		{name: "newline in middle decodes", raw: "Hello&NewLine;World", want: "Hello\nWorld"},

		// a second '&' inside the candidate span is not a single reference
		{name: "legacy then real reference", raw: "&amp&gt;", want: "&amp>"},
		{name: "legacy query then real reference", raw: "&copy=1&gt;", want: "&copy=1>"},
		{name: "bare ampersand then reference", raw: "&&gt;", want: "&>"},

		// numeric references: digit-less stay literal, out-of-range/surrogate
		// and zero become U+FFFD instead of stdlib's wrap-around
		{name: "hex empty literal", raw: "&#x;", want: "&#x;"},
		{name: "hex empty upper literal", raw: "&#X;", want: "&#X;"},
		{name: "digits empty literal", raw: "&#;", want: "&#;"},
		{name: "overflow hex becomes replacement", raw: "&#x100000041;", want: "\uFFFD"},
		{name: "null ref becomes replacement", raw: "&#0;", want: "\uFFFD"},
		{name: "surrogate ref becomes replacement", raw: "&#xD800;", want: "\uFFFD"},
		{name: "padded hex decodes", raw: "&#x00000041;", want: "A"},
		{name: "windows1252 mapping kept", raw: "&#151;", want: "\u2014"},

		// pins for behavior that is already correct
		{name: "case variants decode", raw: "&GT; &Gt; &gt;", want: "> \u226b >"},
		{name: "not vs notin", raw: "&not; &notin;", want: "\u00ac \u2209"},
		{name: "notit literal", raw: "&notit;", want: "&notit;"},
		{name: "section with semicolon literal", raw: "&section;", want: "&section;"},
		{name: "longest named entity decodes", raw: "&CounterClockwiseContourIntegral;", want: "\u2233"},
		{name: "one layer only on triple", raw: "&amp;amp;gt;", want: "&amp;gt;"},
		{name: "empty", raw: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NormalizeTitle(tt.raw); got != tt.want {
				t.Fatalf("NormalizeTitle(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestNormalizeTitleSecondApplicationPeelsAnotherLayer(t *testing.T) {
	// The contract is exactly one application: recombination results decode
	// again on a second pass. Pin this so nobody "fixes" it into a loop.
	once := NormalizeTitle("&amp;gt;")
	if once != "&gt;" {
		t.Fatalf("first pass = %q, want %q", once, "&gt;")
	}
	if twice := NormalizeTitle(once); twice != ">" {
		t.Fatalf("second pass = %q, want %q", twice, ">")
	}
}

func TestNormalizeTitleIdempotent(t *testing.T) {
	// Idempotence holds for ordinary input but NOT for recombination cases:
	// "&amp;gt;" -> "&gt;" -> ">" (decoding &amp; re-synthesizes a new
	// candidate). That mirrors every entity decoder including browsers. The
	// contract is exactly one application at ingest; any future backfill must
	// also be single-pass, never loop-until-stable.
	inputs := []string{
		"Belief =&gt; Actions =&gt; Results",
		"A &amp; B",
		"Use &lt;b&gt; for bold",
		"std::vector<int> primer",
		"kernels &microkernels",
	}
	for _, raw := range inputs {
		once := NormalizeTitle(raw)
		if twice := NormalizeTitle(once); twice != once {
			t.Fatalf("NormalizeTitle not idempotent: %q -> %q -> %q", raw, once, twice)
		}
	}
}

func TestMapItemFallbackGUIDHashesRawTitle(t *testing.T) {
	now := time.Now()
	item := &gofeed.Item{
		Title:           "Belief =&gt; Actions =&gt; Results",
		PublishedParsed: &now,
	}

	first := mapItem(item, nil)
	second := mapItem(item, nil)

	if first.GUID != second.GUID {
		t.Fatalf("fallback GUID must be stable across pulls, got %q and %q", first.GUID, second.GUID)
	}
	if first.Title != "Belief => Actions => Results" {
		t.Fatalf("stored title = %q, want normalized form", first.Title)
	}
	if first.GUID != fallbackGUID(item.Title, item.Content, now.Unix(), true) {
		t.Fatal("fallback GUID must hash the raw title, not the normalized one")
	}
}

// TestFetchAndParseNormalizesHTMLTitles uses the exact byte shapes that make
// gofeed hand titles over with one entity layer still encoded: Atom
// type="html" with double-escaped references (the #97 report) and RSS titles
// wrapped in CDATA. Single-escaped plain titles must keep passing through
// unchanged so an identity NormalizeTitle cannot satisfy this test.
func TestFetchAndParseNormalizesHTMLTitles(t *testing.T) {
	feedXML := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Example &amp;amp; Blog</title>
  <entry>
    <title type="html">Belief =&amp;gt; Actions =&amp;gt; Results</title>
    <id>urn:entry-1</id>
    <updated>2026-01-01T00:00:00Z</updated>
  </entry>
  <entry>
    <title>Plain std::vector&lt;int&gt; primer</title>
    <id>urn:entry-2</id>
    <updated>2026-01-02T00:00:00Z</updated>
  </entry>
</feed>`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/atom+xml")
		_, _ = w.Write([]byte(feedXML))
	}))
	defer server.Close()

	result, err := FetchAndParse(context.Background(), &model.Feed{Link: server.URL}, 5*time.Second, true)
	if err != nil {
		t.Fatalf("FetchAndParse() failed: %v", err)
	}

	if result.FeedTitle != "Example & Blog" {
		t.Fatalf("feed title = %q, want %q", result.FeedTitle, "Example & Blog")
	}

	wantTitles := []string{
		"Belief => Actions => Results",
		"Plain std::vector<int> primer",
	}
	if len(result.Items) != len(wantTitles) {
		t.Fatalf("got %d items, want %d", len(result.Items), len(wantTitles))
	}
	for i, want := range wantTitles {
		if result.Items[i].Title != want {
			t.Fatalf("item %d title = %q, want %q", i, result.Items[i].Title, want)
		}
	}
}

func TestFetchAndParseNormalizesCDATATitles(t *testing.T) {
	feedXML := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>CDATA Demo</title>
    <item>
      <title><![CDATA[Inside CDATA: 5 &lt; 10 &amp;&amp; ok => y]]></title>
      <guid>cdata-1</guid>
      <pubDate>Thu, 01 Jan 2026 00:00:00 GMT</pubDate>
    </item>
  </channel>
</rss>`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(feedXML))
	}))
	defer server.Close()

	result, err := FetchAndParse(context.Background(), &model.Feed{Link: server.URL}, 5*time.Second, true)
	if err != nil {
		t.Fatalf("FetchAndParse() failed: %v", err)
	}

	want := "Inside CDATA: 5 < 10 && ok => y"
	if len(result.Items) != 1 || result.Items[0].Title != want {
		t.Fatalf("title = %q, want %q", result.Items[0].Title, want)
	}
}

func TestParseRetryAfter(t *testing.T) {
	const now = int64(1_700_000_000)
	future := time.Unix(now+3600, 0).UTC()
	past := time.Unix(now-3600, 0).UTC()

	tests := []struct {
		name  string
		value string
		want  int64
	}{
		{name: "delta seconds", value: "120", want: now + 120},
		{name: "delta seconds with whitespace", value: "  45 ", want: now + 45},
		{name: "huge delta saturates instead of overflowing", value: strconv.FormatInt(math.MaxInt64, 10), want: math.MaxInt64},
		{name: "http-date imf-fixdate", value: future.Format(http.TimeFormat), want: now + 3600},
		{name: "http-date rfc850", value: future.Format(time.RFC850), want: now + 3600},
		{name: "http-date asctime", value: future.Format(time.ANSIC), want: now + 3600},
		{name: "http-date in the past", value: past.Format(http.TimeFormat), want: 0},
		{name: "http-date equal to now", value: time.Unix(now, 0).UTC().Format(http.TimeFormat), want: 0},
		{name: "zero seconds", value: "0", want: 0},
		{name: "negative seconds", value: "-30", want: 0},
		{name: "empty", value: "", want: 0},
		{name: "whitespace only", value: "   ", want: 0},
		{name: "garbage", value: "soon", want: 0},
		{name: "fractional seconds", value: "1.5", want: 0},
		{name: "iso 8601 is not an http-date", value: future.Format(time.RFC3339), want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseRetryAfter(tt.value, now); got != tt.want {
				t.Fatalf("parseRetryAfter(%q, %d) = %d, want %d", tt.value, now, got, tt.want)
			}
		})
	}
}

func TestNormalizeSiteURL(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "https", raw: "https://example.com", want: "https://example.com"},
		{name: "http with path and query", raw: "http://example.com/blog?page=2", want: "http://example.com/blog?page=2"},
		{name: "surrounding whitespace", raw: "  https://example.com/  ", want: "https://example.com/"},
		{name: "fragment is stripped", raw: "https://example.com/blog#comments", want: "https://example.com/blog"},
		{name: "fragment only after slash", raw: "https://example.com/#top", want: "https://example.com/"},
		{name: "port is kept", raw: "https://example.com:8443/x", want: "https://example.com:8443/x"},
		{name: "empty", raw: "", want: ""},
		{name: "whitespace only", raw: "  ", want: ""},
		{name: "javascript scheme", raw: "javascript:alert(1)", want: ""},
		{name: "javascript scheme with host-like text", raw: "javascript://example.com/%0aalert(1)", want: ""},
		{name: "data scheme", raw: "data:text/html,<script>alert(1)</script>", want: ""},
		{name: "file scheme", raw: "file:///etc/passwd", want: ""},
		{name: "ftp scheme", raw: "ftp://example.com/file", want: ""},
		{name: "missing host", raw: "https://", want: ""},
		{name: "missing host with path", raw: "https:///path", want: ""},
		{name: "relative path", raw: "/blog/feed", want: ""},
		{name: "scheme-relative", raw: "//example.com/blog", want: ""},
		{name: "bare host", raw: "example.com", want: ""},
		{name: "unparsable", raw: "http://[::1", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeSiteURL(tt.raw); got != tt.want {
				t.Fatalf("normalizeSiteURL(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func FuzzParseRetryAfter(f *testing.F) {
	for _, seed := range []string{
		"", "0", "-1", "120", "  7 ", "9223372036854775807", "99999999999999999999",
		"1.5", "Wed, 21 Oct 2015 07:28:00 GMT", "Sunday, 06-Nov-94 08:49:37 GMT",
		"Sun Nov  6 08:49:37 1994", "not a date", "\x00",
	} {
		f.Add(seed, int64(1_700_000_000))
	}
	f.Add("120", int64(9223372036854775800))
	f.Add("120", int64(-5))

	f.Fuzz(func(t *testing.T, value string, now int64) {
		got := parseRetryAfter(value, now)

		// 0 means "no restriction"; anything else must point strictly into the
		// future, otherwise the scheduler would treat a stale header as a block.
		if now < 0 || now > 1<<50 {
			return
		}
		if got != 0 && got <= now {
			t.Fatalf("parseRetryAfter(%q, %d) = %d, want 0 or a time after now", value, now, got)
		}
	})
}

func FuzzNormalizeSiteURL(f *testing.F) {
	for _, seed := range []string{
		"", "https://example.com", "http://example.com/a#frag", "javascript:alert(1)",
		"//example.com", "/relative", "https://", "http://[::1", "HTTPS://EXAMPLE.COM",
		"https://user:pass@example.com/", "https://example.com/%zz", " \thttps://x.y/ \n",
		"https://example.com/#", "http://a b.com", "\x00http://example.com",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		got := normalizeSiteURL(raw)
		if got == "" {
			return
		}

		parsed, err := url.Parse(got)
		if err != nil {
			t.Fatalf("normalizeSiteURL(%q) = %q, which does not parse: %v", raw, got, err)
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			t.Fatalf("normalizeSiteURL(%q) = %q, scheme %q is not http(s)", raw, got, parsed.Scheme)
		}
		if parsed.Host == "" {
			t.Fatalf("normalizeSiteURL(%q) = %q, has no host", raw, got)
		}
		if strings.Contains(got, "#") {
			t.Fatalf("normalizeSiteURL(%q) = %q, kept a fragment", raw, got)
		}
		if again := normalizeSiteURL(got); again != got {
			t.Fatalf("normalizeSiteURL is not idempotent: %q -> %q -> %q", raw, got, again)
		}
	})
}

// TestFetchAndParseRejectsGzipBomb covers GHSA-4g4r-fr9p-7jph: a small gzip
// response that decodes far past the body limit must fail the fetch instead of
// being parsed into memory and stored.
func TestFetchAndParseRejectsGzipBomb(t *testing.T) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		t.Fatalf("gzip writer: %v", err)
	}
	_, _ = io.WriteString(zw, `<?xml version="1.0"?><rss version="2.0"><channel><title>t</title><item><guid>g</guid><description>`)
	chunk := bytes.Repeat([]byte("A"), 1<<20)
	for written := int64(0); written <= 2*httpc.MaxResponseBodyBytes; written += int64(len(chunk)) {
		_, _ = zw.Write(chunk)
	}
	_, _ = io.WriteString(zw, `</description></item></channel></rss>`)
	if err := zw.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	payload := buf.Bytes()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	result, err := FetchAndParse(context.Background(), &model.Feed{Link: server.URL}, 10*time.Second, true)
	if !errors.Is(err, httpc.ErrResponseTooLarge) {
		t.Fatalf("expected ErrResponseTooLarge, got %v", err)
	}
	if result != nil && len(result.Items) != 0 {
		t.Fatalf("expected no items, got %d", len(result.Items))
	}
}
