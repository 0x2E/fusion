package pull

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0x2E/fusion/internal/config"
	"github.com/0x2E/fusion/internal/model"
	"github.com/0x2E/fusion/internal/store"
)

func TestRefreshFeedPreservesValidatorsWhen304OmitHeaders(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := store.New(dbPath)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer st.Close()

	var requestCount int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count := atomic.AddInt32(&requestCount, 1)
		if count == 1 {
			w.Header().Set("Content-Type", "application/rss+xml")
			w.Header().Set("ETag", `"etag-v1"`)
			w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
			w.Header().Set("Cache-Control", "max-age=86400")
			w.Header().Set("Expires", "Tue, 03 Jan 2006 15:04:05 GMT")
			_, _ = fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Demo</title><link>https://example.com</link>
<item><guid>g1</guid><title>Item</title><link>https://example.com/1</link></item>
</channel></rss>`)
			return
		}

		w.WriteHeader(http.StatusNotModified)
	}))
	defer server.Close()

	feed, err := st.CreateFeed(1, "Feed A", server.URL, "", "", nil)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}

	p := New(st, &config.Config{
		PullInterval:      1800,
		PullTimeout:       5,
		PullConcurrency:   1,
		PullMaxBackoff:    604800,
		AllowPrivateFeeds: true,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := p.RefreshFeed(ctx, feed.ID); err != nil {
		t.Fatalf("first refresh: %v", err)
	}

	if err := p.RefreshFeed(ctx, feed.ID); err != nil {
		t.Fatalf("second refresh: %v", err)
	}

	updatedFeed, err := st.GetFeed(feed.ID)
	if err != nil {
		t.Fatalf("get feed: %v", err)
	}

	if updatedFeed.FetchState.ETag != `"etag-v1"` {
		t.Fatalf("etag = %q, want %q", updatedFeed.FetchState.ETag, `"etag-v1"`)
	}
	if updatedFeed.FetchState.LastModified != "Mon, 02 Jan 2006 15:04:05 GMT" {
		t.Fatalf("last_modified = %q, want %q", updatedFeed.FetchState.LastModified, "Mon, 02 Jan 2006 15:04:05 GMT")
	}
	if updatedFeed.FetchState.CacheControl != "max-age=86400" {
		t.Fatalf("cache_control = %q, want %q", updatedFeed.FetchState.CacheControl, "max-age=86400")
	}

	expires, err := http.ParseTime("Tue, 03 Jan 2006 15:04:05 GMT")
	if err != nil {
		t.Fatalf("parse expires: %v", err)
	}
	if updatedFeed.FetchState.ExpiresAt != expires.Unix() {
		t.Fatalf("expires_at = %d, want %d", updatedFeed.FetchState.ExpiresAt, expires.Unix())
	}
}

func TestRefreshAllWaitsForRunningJobs(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := store.New(dbPath)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer st.Close()

	// The first request blocks until released, so RefreshAll provably has a
	// job in flight while the test checks that it has not returned yet.
	started := make(chan struct{})
	release := make(chan struct{})
	var startedOnce, releaseOnce sync.Once
	releaseJobs := func() { releaseOnce.Do(func() { close(release) }) }

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		startedOnce.Do(func() { close(started) })
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Demo</title><link>https://example.com</link>
<item><guid>%s</guid><title>Item</title><link>https://example.com%s</link></item>
</channel></rss>`, r.URL.Path, r.URL.Path)
	}))
	defer server.Close()
	// Registered last so it runs first: a failing test must not leave the
	// handler blocked, or server.Close would hang.
	defer releaseJobs()

	if _, err := st.CreateFeed(1, "Feed A", server.URL+"/a", "", "", nil); err != nil {
		t.Fatalf("create feed A: %v", err)
	}
	if _, err := st.CreateFeed(1, "Feed B", server.URL+"/b", "", "", nil); err != nil {
		t.Fatalf("create feed B: %v", err)
	}

	p := New(st, &config.Config{
		PullInterval:      1800,
		PullTimeout:       5,
		PullConcurrency:   1,
		PullMaxBackoff:    604800,
		AllowPrivateFeeds: true,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	type refreshResult struct {
		count int
		err   error
	}
	resultCh := make(chan refreshResult, 1)
	go func() {
		count, err := p.RefreshAll(ctx)
		resultCh <- refreshResult{count, err}
	}()

	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("no feed request reached the server")
	}
	// The handler is still blocked, so a returned RefreshAll would mean it
	// did not wait for its running job.
	select {
	case res := <-resultCh:
		t.Fatalf("RefreshAll returned (count=%d, err=%v) while a job was still running", res.count, res.err)
	default:
	}

	releaseJobs()
	var res refreshResult
	select {
	case res = <-resultCh:
	case <-ctx.Done():
		t.Fatal("RefreshAll did not finish after the jobs were released")
	}
	if res.err != nil {
		t.Fatalf("refresh all: %v", res.err)
	}
	if res.count != 2 {
		t.Fatalf("refresh count = %d, want 2", res.count)
	}

	feeds, err := st.ListFeeds()
	if err != nil {
		t.Fatalf("list feeds: %v", err)
	}
	for _, feed := range feeds {
		if feed.FetchState.LastSuccessAt <= 0 {
			t.Fatalf("feed %d last_success_at = %d, want > 0", feed.ID, feed.FetchState.LastSuccessAt)
		}
	}
}

func TestRefreshFeedBackfillsNameFromTitle(t *testing.T) {
	const rssWithTitle = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Tech Daily</title><link>https://example.com</link>
<item><guid>g1</guid><title>Item</title><link>https://example.com/1</link></item>
</channel></rss>`
	const rssWithoutTitle = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><link>https://example.com</link>
<item><guid>g1</guid><title>Item</title><link>https://example.com/1</link></item>
</channel></rss>`

	tests := []struct {
		name       string
		feedName   string
		serverBody string
		wantName   string
	}{
		{
			// Feeds added by URL default their name to the link; a successful
			// pull must replace it with the feed's own channel title.
			name:       "name equal to link is replaced by title",
			feedName:   "", // replaced with server.URL below
			serverBody: rssWithTitle,
			wantName:   "Tech Daily",
		},
		{
			name:       "custom name is kept",
			feedName:   "My Custom Name",
			serverBody: rssWithTitle,
			wantName:   "My Custom Name",
		},
		{
			name:       "feed without title keeps default name",
			feedName:   "", // replaced with server.URL below
			serverBody: rssWithoutTitle,
			wantName:   "", // replaced with server.URL below
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/rss+xml")
				_, _ = fmt.Fprint(w, tt.serverBody)
			}))
			defer server.Close()

			feedName := tt.feedName
			if feedName == "" {
				feedName = server.URL
			}
			wantName := tt.wantName
			if wantName == "" {
				wantName = server.URL
			}

			dbPath := filepath.Join(t.TempDir(), "test.db")
			st, err := store.New(dbPath)
			if err != nil {
				t.Fatalf("create store: %v", err)
			}
			defer st.Close()

			feed, err := st.CreateFeed(1, feedName, server.URL, "", "", nil)
			if err != nil {
				t.Fatalf("create feed: %v", err)
			}

			p := New(st, &config.Config{
				PullInterval:      1800,
				PullTimeout:       5,
				PullConcurrency:   1,
				PullMaxBackoff:    604800,
				AllowPrivateFeeds: true,
			})

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			if err := p.RefreshFeed(ctx, feed.ID); err != nil {
				t.Fatalf("refresh feed: %v", err)
			}

			updated, err := st.GetFeed(feed.ID)
			if err != nil {
				t.Fatalf("get feed: %v", err)
			}
			if updated.Name != wantName {
				t.Fatalf("feed name = %q, want %q", updated.Name, wantName)
			}
		})
	}
}

const (
	testPullInterval   = 1800
	testPullMaxBackoff = 604800
)

func newTestPuller(st *store.Store, allowPrivate bool) *Puller {
	return New(st, &config.Config{
		PullInterval:      testPullInterval,
		PullTimeout:       5,
		PullConcurrency:   2,
		PullMaxBackoff:    testPullMaxBackoff,
		AllowPrivateFeeds: allowPrivate,
	})
}

func newPullTestStore(t *testing.T) *store.Store {
	t.Helper()

	st, err := store.New(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func refreshAndGet(t *testing.T, p *Puller, st *store.Store, feedID int64) *model.Feed {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := p.RefreshFeed(ctx, feedID); err != nil {
		t.Fatalf("refresh feed: %v", err)
	}
	feed, err := st.GetFeed(feedID)
	if err != nil {
		t.Fatalf("get feed: %v", err)
	}
	return feed
}

const validRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Demo</title><link>https://example.com</link>
<item><guid>g1</guid><title>Item</title><link>https://example.com/1</link></item>
</channel></rss>`

// TestPullFeedPersistsFailureState drives each failure mode through the real
// fetch path and checks the fetch state the scheduler will act on.
func TestPullFeedPersistsFailureState(t *testing.T) {
	retryDate := time.Now().Add(3 * time.Hour).UTC().Truncate(time.Second)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/http500":
			w.WriteHeader(http.StatusInternalServerError)
		case "/retry-seconds":
			w.Header().Set("Retry-After", "7200")
			w.WriteHeader(http.StatusTooManyRequests)
		case "/retry-date":
			w.Header().Set("Retry-After", retryDate.Format(http.TimeFormat))
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/retry-past":
			w.Header().Set("Retry-After", time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat))
			w.WriteHeader(http.StatusTooManyRequests)
		case "/retry-garbage":
			w.Header().Set("Retry-After", "later")
			w.WriteHeader(http.StatusTooManyRequests)
		case "/malformed":
			w.Header().Set("Content-Type", "application/rss+xml")
			_, _ = fmt.Fprint(w, `<rss version="2.0"><channel><title>Broken`)
		case "/not-a-feed":
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<html><body>hello</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	// A server that is gone: the connection is refused.
	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()

	tests := []struct {
		name       string
		link       string
		wantStatus int
		wantError  string
		// wantRetryAfter is the exact retry_after_until; 0 means none recorded.
		wantRetryAfter int64
		// retryAfterRelative asserts retry_after_until is now+N seconds instead.
		retryAfterRelative int64
		// minDelay is the least next_check_at must lie after the check.
		minDelay int64
	}{
		{
			name:       "http 500",
			link:       server.URL + "/http500",
			wantStatus: 500,
			wantError:  "HTTP 500",
			// First failure backs off past the plain interval.
			minDelay: testPullInterval + 1,
		},
		{
			name:               "429 with delta-seconds Retry-After",
			link:               server.URL + "/retry-seconds",
			wantStatus:         429,
			wantError:          "HTTP 429",
			retryAfterRelative: 7200,
			minDelay:           7200,
		},
		{
			name:           "503 with HTTP-date Retry-After",
			link:           server.URL + "/retry-date",
			wantStatus:     503,
			wantError:      "HTTP 503",
			wantRetryAfter: retryDate.Unix(),
			minDelay:       3*3600 - 5,
		},
		{
			name:       "Retry-After in the past is ignored",
			link:       server.URL + "/retry-past",
			wantStatus: 429,
			wantError:  "HTTP 429",
			minDelay:   testPullInterval + 1,
		},
		{
			name:       "unparsable Retry-After is ignored",
			link:       server.URL + "/retry-garbage",
			wantStatus: 429,
			wantError:  "HTTP 429",
			minDelay:   testPullInterval + 1,
		},
		{
			name:       "malformed xml",
			link:       server.URL + "/malformed",
			wantStatus: 200,
			wantError:  "parse feed",
			minDelay:   testPullInterval + 1,
		},
		{
			name:       "html instead of a feed",
			link:       server.URL + "/not-a-feed",
			wantStatus: 200,
			wantError:  "parse feed",
			minDelay:   testPullInterval + 1,
		},
		{
			name:       "connection refused",
			link:       closedURL + "/feed",
			wantStatus: 0,
			wantError:  "fetch feed",
			minDelay:   testPullInterval + 1,
		},
	}

	st := newPullTestStore(t)
	p := newTestPuller(st, true)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			created, err := st.CreateFeed(1, tt.name, tt.link, "", "", nil)
			if err != nil {
				t.Fatalf("create feed: %v", err)
			}

			start := time.Now().Unix()
			feed := refreshAndGet(t, p, st, created.ID)
			end := time.Now().Unix()
			fs := feed.FetchState

			if fs.ConsecutiveFailures != 1 {
				t.Errorf("consecutive_failures = %d, want 1", fs.ConsecutiveFailures)
			}
			if fs.LastHTTPStatus != tt.wantStatus {
				t.Errorf("last_http_status = %d, want %d", fs.LastHTTPStatus, tt.wantStatus)
			}
			if !strings.Contains(fs.LastError, tt.wantError) {
				t.Errorf("last_error = %q, want it to contain %q", fs.LastError, tt.wantError)
			}
			if fs.LastErrorAt < start || fs.LastErrorAt > end || fs.LastCheckedAt != fs.LastErrorAt {
				t.Errorf("last_error_at = %d, last_checked_at = %d, want both within [%d, %d]", fs.LastErrorAt, fs.LastCheckedAt, start, end)
			}
			if fs.LastSuccessAt != 0 {
				t.Errorf("last_success_at = %d, want 0 for a feed that never succeeded", fs.LastSuccessAt)
			}

			switch {
			case tt.retryAfterRelative > 0:
				if fs.RetryAfterUntil < start+tt.retryAfterRelative || fs.RetryAfterUntil > end+tt.retryAfterRelative {
					t.Errorf("retry_after_until = %d, want now+%ds within [%d, %d]", fs.RetryAfterUntil, tt.retryAfterRelative, start+tt.retryAfterRelative, end+tt.retryAfterRelative)
				}
			default:
				if fs.RetryAfterUntil != tt.wantRetryAfter {
					t.Errorf("retry_after_until = %d, want %d", fs.RetryAfterUntil, tt.wantRetryAfter)
				}
			}

			if delay := fs.NextCheckAt - fs.LastCheckedAt; delay < tt.minDelay {
				t.Errorf("next_check_at is %ds after the check, want at least %ds", delay, tt.minDelay)
			}
			if fs.RetryAfterUntil > 0 && fs.NextCheckAt < fs.RetryAfterUntil {
				t.Errorf("next_check_at = %d is before retry_after_until = %d, the server's request would be ignored", fs.NextCheckAt, fs.RetryAfterUntil)
			}
			if limit := fs.LastCheckedAt + testPullMaxBackoff; fs.NextCheckAt > limit {
				t.Errorf("next_check_at = %d exceeds the max backoff bound %d", fs.NextCheckAt, limit)
			}
		})
	}
}

func TestPullFeedRecordsFailureWhenItemsCannotBeSaved(t *testing.T) {
	var phase atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch phase.Load() {
		case 1:
			w.Header().Set("Content-Type", "application/rss+xml")
			w.Header().Set("ETag", `"etag-saved"`)
			w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
			_, _ = fmt.Fprint(w, validRSS)
		case 2:
			w.WriteHeader(http.StatusInternalServerError)
		case 3:
			w.Header().Set("Content-Type", "application/rss+xml")
			w.Header().Set("ETag", `"etag-unsaved"`)
			w.Header().Set("Last-Modified", "Tue, 03 Jan 2006 15:04:05 GMT")
			_, _ = fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Demo</title><link>https://example.com</link>
<item><guid>g2</guid><title>Second</title><link>https://example.com/2</link></item>
</channel></rss>`)
		}
	}))
	defer server.Close()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := store.New(dbPath)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	p := newTestPuller(st, true)

	created, err := st.CreateFeed(1, "Demo", server.URL, "", "", nil)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}

	phase.Store(1)
	first := refreshAndGet(t, p, st, created.ID)
	if first.FetchState.ETag != `"etag-saved"` {
		t.Fatalf("seed pull etag = %q, want saved etag", first.FetchState.ETag)
	}

	// Seed a stale error so the test proves the item-write failure replaces it
	// rather than leaving the previous failure's state untouched.
	phase.Store(2)
	failed := refreshAndGet(t, p, st, created.ID)
	if failed.FetchState.ConsecutiveFailures != 1 {
		t.Fatalf("seed failure consecutive_failures = %d, want 1", failed.FetchState.ConsecutiveFailures)
	}
	previous := failed.FetchState

	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer rawDB.Close()
	if _, err := rawDB.Exec(`CREATE TRIGGER fail_item_inserts BEFORE INSERT ON items BEGIN SELECT RAISE(ABORT, 'item writes disabled'); END`); err != nil {
		t.Fatalf("create failing trigger: %v", err)
	}

	phase.Store(3)
	feed := refreshAndGet(t, p, st, created.ID)
	fs := feed.FetchState

	if fs.LastError == "" || fs.LastError == previous.LastError {
		t.Errorf("last_error = %q, want a new error replacing %q", fs.LastError, previous.LastError)
	}
	if !strings.Contains(fs.LastError, "save items") || !strings.Contains(fs.LastError, "item writes disabled") {
		t.Errorf("last_error = %q, want it to say the items could not be saved and wrap the store error", fs.LastError)
	}
	if fs.LastHTTPStatus != http.StatusOK {
		t.Errorf("last_http_status = %d, want the fetched 200", fs.LastHTTPStatus)
	}
	if fs.ConsecutiveFailures != previous.ConsecutiveFailures+1 {
		t.Errorf("consecutive_failures = %d, want %d", fs.ConsecutiveFailures, previous.ConsecutiveFailures+1)
	}
	if fs.NextCheckAt <= previous.NextCheckAt {
		t.Errorf("next_check_at = %d, want it advanced past the previous failure %d", fs.NextCheckAt, previous.NextCheckAt)
	}
	if fs.LastSuccessAt != first.FetchState.LastSuccessAt {
		t.Errorf("last_success_at = %d, want it unchanged at %d", fs.LastSuccessAt, first.FetchState.LastSuccessAt)
	}
	if fs.ETag != `"etag-saved"` {
		t.Errorf("etag = %q, want the previously stored %q", fs.ETag, `"etag-saved"`)
	}
	if fs.LastModified != "Mon, 02 Jan 2006 15:04:05 GMT" {
		t.Errorf("last_modified = %q, want the previously stored value", fs.LastModified)
	}
	if feed.ItemCount != 1 {
		t.Errorf("item_count = %d, want only the first pull's item", feed.ItemCount)
	}
}

func TestPullFeedBlocksPrivateTargetsWhenNotAllowed(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = fmt.Fprint(w, validRSS)
	}))
	defer server.Close()

	st := newPullTestStore(t)
	created, err := st.CreateFeed(1, "Loopback", server.URL, "", "", nil)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}

	feed := refreshAndGet(t, newTestPuller(st, false), st, created.ID)

	if got := hits.Load(); got != 0 {
		t.Fatalf("the SSRF-blocked feed reached the server %d times", got)
	}
	fs := feed.FetchState
	if fs.ConsecutiveFailures != 1 || fs.LastHTTPStatus != 0 {
		t.Fatalf("fetch state = %+v, want one failure with no HTTP status", fs)
	}
	if !strings.Contains(fs.LastError, "validate feed url") {
		t.Fatalf("last_error = %q, want a URL validation failure", fs.LastError)
	}
	if fs.NextCheckAt <= fs.LastCheckedAt {
		t.Fatalf("next_check_at = %d, want it after last_checked_at = %d so a blocked feed is not retried in a loop", fs.NextCheckAt, fs.LastCheckedAt)
	}
	if feed.UnreadCount != 0 || feed.ItemCount != 0 {
		t.Fatalf("a blocked feed stored %d items", feed.ItemCount)
	}
}

func TestPullFeedFailuresAccumulateAndSuccessClearsThem(t *testing.T) {
	var healthy atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !healthy.Load() {
			w.Header().Set("Retry-After", "3600")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = fmt.Fprint(w, validRSS)
	}))
	defer server.Close()

	st := newPullTestStore(t)
	p := newTestPuller(st, true)
	created, err := st.CreateFeed(1, "Flaky", server.URL, "", "", nil)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}

	var previousNext int64
	for i := int64(1); i <= 3; i++ {
		fs := refreshAndGet(t, p, st, created.ID).FetchState
		if fs.ConsecutiveFailures != i {
			t.Fatalf("after failure %d consecutive_failures = %d", i, fs.ConsecutiveFailures)
		}
		if fs.NextCheckAt < previousNext {
			t.Fatalf("next_check_at went backwards on failure %d: %d < %d", i, fs.NextCheckAt, previousNext)
		}
		previousNext = fs.NextCheckAt
	}

	healthy.Store(true)
	feed := refreshAndGet(t, p, st, created.ID)
	fs := feed.FetchState
	if fs.ConsecutiveFailures != 0 {
		t.Errorf("consecutive_failures = %d after a success, want 0", fs.ConsecutiveFailures)
	}
	if fs.LastError != "" {
		t.Errorf("last_error = %q after a success, want it cleared", fs.LastError)
	}
	if fs.RetryAfterUntil != 0 {
		t.Errorf("retry_after_until = %d after a success without the header, want 0", fs.RetryAfterUntil)
	}
	if fs.LastHTTPStatus != http.StatusOK || fs.LastSuccessAt == 0 {
		t.Errorf("fetch state = %+v, want a recorded 200 success", fs)
	}
	if feed.ItemCount != 1 {
		t.Errorf("item_count = %d, want the recovered feed's item stored", feed.ItemCount)
	}
}

func TestRefreshAllSkipsSuspendedFeeds(t *testing.T) {
	var mu sync.Mutex
	hitPaths := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hitPaths[r.URL.Path]++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = fmt.Fprint(w, validRSS)
	}))
	defer server.Close()

	st := newPullTestStore(t)
	active, err := st.CreateFeed(1, "Active", server.URL+"/active", "", "", nil)
	if err != nil {
		t.Fatalf("create active feed: %v", err)
	}
	suspended, err := st.CreateFeed(1, "Suspended", server.URL+"/suspended", "", "", nil)
	if err != nil {
		t.Fatalf("create suspended feed: %v", err)
	}
	isSuspended := true
	if err := st.UpdateFeed(suspended.ID, store.UpdateFeedParams{Suspended: &isSuspended}); err != nil {
		t.Fatalf("suspend feed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	count, err := newTestPuller(st, true).RefreshAll(ctx)
	if err != nil {
		t.Fatalf("refresh all: %v", err)
	}
	if count != 1 {
		t.Fatalf("refresh count = %d, want only the active feed", count)
	}

	mu.Lock()
	defer mu.Unlock()
	if hitPaths["/active"] != 1 || hitPaths["/suspended"] != 0 {
		t.Fatalf("requests = %v, want one for /active and none for /suspended", hitPaths)
	}

	got, err := st.GetFeed(suspended.ID)
	if err != nil {
		t.Fatalf("get suspended feed: %v", err)
	}
	if got.FetchState.LastCheckedAt != 0 {
		t.Fatalf("the suspended feed's fetch state was touched: %+v", got.FetchState)
	}
	if fresh, _ := st.GetFeed(active.ID); fresh.FetchState.LastSuccessAt == 0 {
		t.Fatal("the active feed was not recorded as pulled")
	}
}

func TestRefreshFeedsDispatchesOnlyRequestedFeeds(t *testing.T) {
	var mu sync.Mutex
	hitPaths := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hitPaths[r.URL.Path]++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = fmt.Fprint(w, validRSS)
	}))
	defer server.Close()

	st := newPullTestStore(t)
	requestedA, err := st.CreateFeed(1, "Requested A", server.URL+"/a", "", "", nil)
	if err != nil {
		t.Fatalf("create feed A: %v", err)
	}
	omittedB, err := st.CreateFeed(1, "Omitted B", server.URL+"/b", "", "", nil)
	if err != nil {
		t.Fatalf("create feed B: %v", err)
	}
	requestedC, err := st.CreateFeed(1, "Requested C", server.URL+"/c", "", "", nil)
	if err != nil {
		t.Fatalf("create feed C: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	count, err := newTestPuller(st, true).RefreshFeeds(ctx, []int64{requestedA.ID, requestedC.ID, 999999})
	if err != nil {
		t.Fatalf("refresh feeds: %v", err)
	}
	if count != 2 {
		t.Fatalf("refresh count = %d, want 2", count)
	}

	mu.Lock()
	defer mu.Unlock()
	if hitPaths["/a"] != 1 || hitPaths["/c"] != 1 {
		t.Fatalf("requests = %v, want one each for /a and /c", hitPaths)
	}
	if hitPaths["/b"] != 0 {
		t.Fatalf("requests = %v, want none for /b", hitPaths)
	}

	gotB, err := st.GetFeed(omittedB.ID)
	if err != nil {
		t.Fatalf("get omitted feed: %v", err)
	}
	if gotB.FetchState.LastCheckedAt != 0 {
		t.Fatalf("the omitted feed's fetch state was touched: %+v", gotB.FetchState)
	}
}

func TestRefreshFeedsSkipsSuspendedFeedsInSubset(t *testing.T) {
	var mu sync.Mutex
	hitPaths := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hitPaths[r.URL.Path]++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = fmt.Fprint(w, validRSS)
	}))
	defer server.Close()

	st := newPullTestStore(t)
	active, err := st.CreateFeed(1, "Active", server.URL+"/active", "", "", nil)
	if err != nil {
		t.Fatalf("create active feed: %v", err)
	}
	suspended, err := st.CreateFeed(1, "Suspended", server.URL+"/suspended", "", "", nil)
	if err != nil {
		t.Fatalf("create suspended feed: %v", err)
	}
	isSuspended := true
	if err := st.UpdateFeed(suspended.ID, store.UpdateFeedParams{Suspended: &isSuspended}); err != nil {
		t.Fatalf("suspend feed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	count, err := newTestPuller(st, true).RefreshFeeds(ctx, []int64{active.ID, suspended.ID})
	if err != nil {
		t.Fatalf("refresh feeds: %v", err)
	}
	if count != 1 {
		t.Fatalf("refresh count = %d, want only the active feed", count)
	}

	mu.Lock()
	defer mu.Unlock()
	if hitPaths["/active"] != 1 || hitPaths["/suspended"] != 0 {
		t.Fatalf("requests = %v, want one for /active and none for /suspended", hitPaths)
	}

	got, err := st.GetFeed(suspended.ID)
	if err != nil {
		t.Fatalf("get suspended feed: %v", err)
	}
	if got.FetchState.LastCheckedAt != 0 {
		t.Fatalf("the suspended feed's fetch state was touched: %+v", got.FetchState)
	}
}

func TestPullFeedFillsSiteURL(t *testing.T) {
	rssWithLink := func(link string) string {
		return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Demo</title><link>%s</link>
<item><guid>g1</guid><title>Item</title><link>/post/1</link></item>
</channel></rss>`, link)
	}

	tests := []struct {
		name        string
		channelLink string
		existing    string
		want        string
	}{
		{name: "empty site url is filled from the channel link", channelLink: "https://blog.example.com/", want: "https://blog.example.com/"},
		{name: "fragment is stripped from the channel link", channelLink: "https://blog.example.com/home#top", want: "https://blog.example.com/home"},
		{name: "a user-set site url is kept", channelLink: "https://blog.example.com/", existing: "https://mine.example.org", want: "https://mine.example.org"},
		{name: "a javascript channel link is never stored", channelLink: "javascript:alert(1)", want: ""},
		{name: "a relative channel link is never stored", channelLink: "/about", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/rss+xml")
				_, _ = fmt.Fprint(w, rssWithLink(tt.channelLink))
			}))
			defer server.Close()

			st := newPullTestStore(t)
			created, err := st.CreateFeed(1, "Demo", server.URL, tt.existing, "", nil)
			if err != nil {
				t.Fatalf("create feed: %v", err)
			}

			feed := refreshAndGet(t, newTestPuller(st, true), st, created.ID)
			if feed.SiteURL != tt.want {
				t.Fatalf("site_url = %q, want %q", feed.SiteURL, tt.want)
			}
			if feed.FetchState.ConsecutiveFailures != 0 {
				t.Fatalf("the pull failed: %q", feed.FetchState.LastError)
			}
		})
	}
}
