package pull

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0x2E/fusion/internal/config"
)

// joinWaitLogHandler reports the debug line emitted when a pull joins an
// in-flight pull of the same feed. It gives tests an exact signal that the
// second caller reached the deduplication point without sleeping.
type joinWaitLogHandler struct {
	ch chan<- int64
}

func (h *joinWaitLogHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *joinWaitLogHandler) Handle(_ context.Context, r slog.Record) error {
	if r.Message != "feed pull already in flight, waiting" {
		return nil
	}
	var feedID int64
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "feed_id" {
			feedID = a.Value.Int64()
		}
		return true
	})
	select {
	case h.ch <- feedID:
	default:
	}
	return nil
}

func (h *joinWaitLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *joinWaitLogHandler) WithGroup(string) slog.Handler      { return h }

func TestConcurrentPullsOfSameFeedRunOnce(t *testing.T) {
	st := newPullTestStore(t)

	joins := make(chan int64, 1)
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(&joinWaitLogHandler{ch: joins}))
	t.Cleanup(func() { slog.SetDefault(previousLogger) })

	var feedHits, articleHits atomic.Int32
	firstFeed := make(chan struct{})
	secondFeed := make(chan struct{}, 1)
	releaseFeed := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseFeed) }) }

	articleServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		articleHits.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(articleBody("ARTICLE-MARKER", 10)))
	}))
	defer articleServer.Close()

	feedServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch hit := feedHits.Add(1); hit {
		case 1:
			close(firstFeed)
		case 2:
			select {
			case secondFeed <- struct{}{}:
			default:
			}
		}
		select {
		case <-releaseFeed:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Concurrent Feed</title><link>https://example.com</link>
<item><guid>g1</guid><title>Item</title><link>%s/article</link><description>&lt;p&gt;Short excerpt.&lt;/p&gt;</description></item>
</channel></rss>`, articleServer.URL)
	}))
	defer feedServer.Close()
	defer release()

	feed := createFullContentFeed(t, st, feedServer.URL+"/feed.xml", true)
	p := newTestPuller(st, true)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		p.pullDue(ctx)
	}()

	select {
	case <-firstFeed:
	case <-ctx.Done():
		t.Fatal("scheduled pull did not request the feed")
	}

	refreshDone := make(chan error, 1)
	go func() {
		refreshDone <- p.RefreshFeed(ctx, feed.ID)
	}()

	select {
	case id := <-joins:
		if id != feed.ID {
			t.Fatalf("joined feed_id = %d, want %d", id, feed.ID)
		}
	case <-secondFeed:
	case <-ctx.Done():
		t.Fatal("second pull neither joined nor requested the feed")
	}

	// A manual refresh must not return before the in-flight pull finishes.
	select {
	case err := <-refreshDone:
		t.Fatalf("RefreshFeed returned (err=%v) while the first pull was still running", err)
	default:
	}

	release()

	select {
	case <-firstDone:
	case <-ctx.Done():
		t.Fatal("scheduled pull did not finish")
	}
	select {
	case err := <-refreshDone:
		if err != nil {
			t.Fatalf("refresh feed: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("RefreshFeed did not finish after the in-flight pull completed")
	}

	if got := feedHits.Load(); got != 1 {
		t.Fatalf("feed requests = %d, want 1", got)
	}
	if got := articleHits.Load(); got != 1 {
		t.Fatalf("article requests = %d, want 1", got)
	}
}

func TestConcurrentPullsOfDifferentFeedsRunInParallel(t *testing.T) {
	st := newPullTestStore(t)

	started := make(chan struct{}, 2)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseAll := func() { releaseOnce.Do(func() { close(release) }) }

	var mu sync.Mutex
	hits := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()

		started <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = fmt.Fprint(w, validRSS)
	}))
	defer server.Close()
	defer releaseAll()

	feedA, err := st.CreateFeed(1, "Feed A", server.URL+"/a", "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed A: %v", err)
	}
	feedB, err := st.CreateFeed(1, "Feed B", server.URL+"/b", "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed B: %v", err)
	}

	p := New(st, &config.Config{
		PullInterval:      1800,
		PullTimeout:       5,
		PullConcurrency:   2,
		PullMaxBackoff:    604800,
		AllowPrivateFeeds: true,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	errs := make(chan error, 2)
	go func() { errs <- p.RefreshFeed(ctx, feedA.ID) }()
	go func() { errs <- p.RefreshFeed(ctx, feedB.ID) }()

	// Both requests must reach the server before either gets a response;
	// otherwise the second feed was queued behind the first.
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("feeds did not pull concurrently")
		}
	}
	releaseAll()

	for i := 0; i < 2; i++ {
		select {
		case err := <-errs:
			if err != nil {
				t.Fatalf("refresh feed: %v", err)
			}
		case <-ctx.Done():
			t.Fatal("refresh did not finish")
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if hits["/a"] != 1 || hits["/b"] != 1 {
		t.Fatalf("feed requests = %v, want one each", hits)
	}
}
