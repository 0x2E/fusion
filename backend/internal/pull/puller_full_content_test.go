package pull

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0x2E/fusion/internal/model"
	"github.com/0x2E/fusion/internal/pkg/httpc"
	"github.com/0x2E/fusion/internal/store"
)

type fullContentItem struct {
	GUID    string
	Title   string
	Link    string
	Excerpt string
}

type fullContentArticle struct {
	Status      int
	ContentType string
	Body        string
	Delay       time.Duration
}

type fullContentServer struct {
	server      *httptest.Server
	mu          sync.Mutex
	items       []fullContentItem
	articles    map[string]fullContentArticle
	hits        map[string]int
	inFlight    atomic.Int32
	maxInFlight atomic.Int32
}

func newFullContentServer(t *testing.T, articles map[string]fullContentArticle, items ...fullContentItem) *fullContentServer {
	t.Helper()

	if articles == nil {
		articles = make(map[string]fullContentArticle)
	}
	s := &fullContentServer{
		articles: articles,
		items:    items,
		hits:     make(map[string]int),
	}
	s.server = httptest.NewServer(http.HandlerFunc(s.serveHTTP))
	t.Cleanup(s.server.Close)
	return s
}

func (s *fullContentServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if r.URL.Path == "/feed.xml" {
		items := append([]fullContentItem(nil), s.items...)
		s.mu.Unlock()
		s.writeFeed(w, items)
		return
	}
	s.hits[r.URL.Path]++
	article, ok := s.articles[r.URL.Path]
	s.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	current := s.inFlight.Add(1)
	defer s.inFlight.Add(-1)
	for {
		max := s.maxInFlight.Load()
		if current <= max || s.maxInFlight.CompareAndSwap(max, current) {
			break
		}
	}
	if article.Delay > 0 {
		select {
		case <-time.After(article.Delay):
		case <-r.Context().Done():
			return
		}
	}
	if article.ContentType != "" {
		w.Header().Set("Content-Type", article.ContentType)
	}
	if article.Status != 0 {
		w.WriteHeader(article.Status)
	}
	_, _ = w.Write([]byte(article.Body))
}

func (s *fullContentServer) writeFeed(w http.ResponseWriter, items []fullContentItem) {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel>`)
	body.WriteString(`<title>Full Content Feed</title><link>` + s.server.URL + `</link>`)
	for _, item := range items {
		body.WriteString(`<item>`)
		body.WriteString(`<guid>` + html.EscapeString(item.GUID) + `</guid>`)
		body.WriteString(`<title>` + html.EscapeString(item.Title) + `</title>`)
		body.WriteString(`<link>` + html.EscapeString(item.Link) + `</link>`)
		body.WriteString(`<description>` + html.EscapeString(item.Excerpt) + `</description>`)
		body.WriteString(`</item>`)
	}
	body.WriteString(`</channel></rss>`)
	w.Header().Set("Content-Type", "application/rss+xml")
	_, _ = w.Write([]byte(body.String()))
}

func (s *fullContentServer) setItems(items ...fullContentItem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = items
}

func (s *fullContentServer) setArticle(path string, article fullContentArticle) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.articles[path] = article
}

func (s *fullContentServer) hitCount(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits[path]
}

func (s *fullContentServer) totalHits() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	total := 0
	for _, count := range s.hits {
		total += count
	}
	return total
}

func articleBody(marker string, repeats int) string {
	return `<!doctype html><html><head><title>Article</title></head><body><article><h1>Article</h1><p>` +
		strings.Repeat("This is the full article body with enough words for extraction. "+marker+" ", repeats) +
		`</p></article></body></html>`
}

func createFullContentFeed(t *testing.T, st *store.Store, link string, enabled bool) *model.Feed {
	t.Helper()
	feed, err := st.CreateFeed(1, "Full Content Feed", link, "", "", nil, enabled)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	return feed
}

func TestPullSkipsFullContentWhenOptionOff(t *testing.T) {
	st := newPullTestStore(t)
	s := newFullContentServer(t, nil)
	s.setArticle("/articles/one", fullContentArticle{Status: http.StatusOK, ContentType: "text/html", Body: articleBody("ARTICLE-MARKER", 10)})
	s.setItems(fullContentItem{
		GUID: "g1", Title: "Item", Link: s.server.URL + "/articles/one",
		Excerpt: "<p>Short excerpt.</p>",
	})
	feed := createFullContentFeed(t, st, s.server.URL+"/feed.xml", false)

	refreshAndGet(t, newTestPuller(st, true), st, feed.ID)

	if got := s.totalHits(); got != 0 {
		t.Fatalf("article requests = %d, want 0 when option is off", got)
	}
	items := listItemsByTitle(t, st, feed.ID)
	if got := items["Item"].Content; got != "<p>Short excerpt.</p>" {
		t.Fatalf("item content = %q, want the feed excerpt", got)
	}
}

func TestPullReplacesContentWithLongerExtractedArticle(t *testing.T) {
	st := newPullTestStore(t)
	s := newFullContentServer(t, nil)
	s.setArticle("/articles/one", fullContentArticle{Status: http.StatusOK, ContentType: "text/html; charset=utf-8", Body: articleBody("ARTICLE-MARKER", 10)})
	s.setItems(fullContentItem{
		GUID: "g1", Title: "Item", Link: s.server.URL + "/articles/one",
		Excerpt: "<p>Short excerpt.</p>",
	})
	feed := createFullContentFeed(t, st, s.server.URL+"/feed.xml", true)

	refreshAndGet(t, newTestPuller(st, true), st, feed.ID)

	if got := s.hitCount("/articles/one"); got != 1 {
		t.Fatalf("article requests = %d, want 1", got)
	}
	content := listItemsByTitle(t, st, feed.ID)["Item"].Content
	if !strings.Contains(content, "ARTICLE-MARKER") {
		t.Fatalf("stored content = %q, want the extracted article", content)
	}
}

func TestPullFetchesFullContentSequentially(t *testing.T) {
	st := newPullTestStore(t)
	s := newFullContentServer(t, nil)
	items := make([]fullContentItem, 0, 4)
	for i := 1; i <= 4; i++ {
		path := fmt.Sprintf("/articles/%d", i)
		s.setArticle(path, fullContentArticle{
			Status:      http.StatusOK,
			ContentType: "text/html",
			Body:        articleBody(fmt.Sprintf("ARTICLE-%d", i), 10),
			Delay:       30 * time.Millisecond,
		})
		items = append(items, fullContentItem{
			GUID: fmt.Sprintf("g%d", i), Title: fmt.Sprintf("Item %d", i),
			Link: s.server.URL + path, Excerpt: "<p>Short excerpt.</p>",
		})
	}
	s.setItems(items...)
	feed := createFullContentFeed(t, st, s.server.URL+"/feed.xml", true)

	refreshAndGet(t, newTestPuller(st, true), st, feed.ID)

	if got := s.maxInFlight.Load(); got != 1 {
		t.Fatalf("max in-flight article requests = %d, want 1", got)
	}
	if got := s.totalHits(); got != len(items) {
		t.Fatalf("article requests = %d, want %d", got, len(items))
	}
	stored := listItemsByTitle(t, st, feed.ID)
	for _, item := range items {
		if content := stored[item.Title].Content; !strings.Contains(content, "ARTICLE-") {
			t.Fatalf("item %q content = %q, want extracted article", item.Title, content)
		}
	}
}

func TestPullFullContentContinuesAfterCallerDeadline(t *testing.T) {
	st := newPullTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	articleServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Hold the first article until the caller's deadline expires so the
		// test proves later requests still run past that deadline.
		if r.URL.Path == "/articles/1" {
			<-ctx.Done()
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(articleBody("ARTICLE-MARKER", 10)))
	}))
	defer articleServer.Close()

	s := newFullContentServer(t, nil)
	items := make([]fullContentItem, 0, 3)
	for i := 1; i <= 3; i++ {
		items = append(items, fullContentItem{
			GUID: fmt.Sprintf("g%d", i), Title: fmt.Sprintf("Item %d", i),
			Link:    fmt.Sprintf("%s/articles/%d", articleServer.URL, i),
			Excerpt: "<p>Short excerpt.</p>",
		})
	}
	s.setItems(items...)
	feed := createFullContentFeed(t, st, s.server.URL+"/feed.xml", true)

	p := newTestPuller(st, true)
	if err := p.RefreshFeed(ctx, feed.ID); err != nil {
		t.Fatalf("refresh feed: %v", err)
	}
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("caller context error = %v, want deadline exceeded", ctx.Err())
	}

	stored := listItemsByTitle(t, st, feed.ID)
	if len(stored) != len(items) {
		t.Fatalf("stored items = %d, want %d", len(stored), len(items))
	}
	for _, item := range items {
		if content := stored[item.Title].Content; !strings.Contains(content, "ARTICLE-MARKER") {
			t.Fatalf("item %q content = %q, want extracted article after deadline", item.Title, content)
		}
	}
}

func TestPullKeepsFeedContentWhenArticleIsShorter(t *testing.T) {
	st := newPullTestStore(t)
	s := newFullContentServer(t, nil)
	s.setArticle("/articles/one", fullContentArticle{Status: http.StatusOK, ContentType: "text/html", Body: articleBody("ARTICLE-MARKER", 10)})
	excerpt := "<p>" + strings.Repeat("A long feed excerpt with plenty of words. ", 100) + "</p>"
	s.setItems(fullContentItem{
		GUID: "g1", Title: "Item", Link: s.server.URL + "/articles/one",
		Excerpt: excerpt,
	})
	feed := createFullContentFeed(t, st, s.server.URL+"/feed.xml", true)

	refreshAndGet(t, newTestPuller(st, true), st, feed.ID)

	if got := s.hitCount("/articles/one"); got != 1 {
		t.Fatalf("article requests = %d, want 1", got)
	}
	if got := listItemsByTitle(t, st, feed.ID)["Item"].Content; got != excerpt {
		t.Fatalf("item content was replaced by a shorter article: %q", got)
	}
}

func TestPullKeepsFeedContentWhenArticleFetchFails(t *testing.T) {
	tests := []struct {
		name    string
		article fullContentArticle
	}{
		{
			name:    "403 anti-bot page",
			article: fullContentArticle{Status: http.StatusForbidden, ContentType: "text/html", Body: `<html><body><p>Access denied. This page is unavailable to automated readers and requires a browser with JavaScript enabled. Please verify you are human before continuing to the content you requested.</p></body></html>`},
		},
		{
			name:    "non-HTML response",
			article: fullContentArticle{Status: http.StatusOK, ContentType: "application/json", Body: `{"error":"not html","payload":"` + strings.Repeat("data", 100) + `"}`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := newPullTestStore(t)
			s := newFullContentServer(t, nil)
			s.setArticle("/articles/one", tt.article)
			excerpt := "<p>Short excerpt.</p>"
			s.setItems(fullContentItem{
				GUID: "g1", Title: "Item", Link: s.server.URL + "/articles/one",
				Excerpt: excerpt,
			})
			feed := createFullContentFeed(t, st, s.server.URL+"/feed.xml", true)

			updated := refreshAndGet(t, newTestPuller(st, true), st, feed.ID)

			if got := listItemsByTitle(t, st, feed.ID)["Item"].Content; got != excerpt {
				t.Fatalf("item content = %q, want the feed excerpt", got)
			}
			fs := updated.FetchState
			if fs.ConsecutiveFailures != 0 || fs.LastSuccessAt == 0 || fs.LastHTTPStatus != http.StatusOK || fs.LastError != "" {
				t.Fatalf("feed fetch state = %+v, want a successful pull despite the article failure", fs)
			}
		})
	}
}

func TestPullDoesNotRefetchExistingItems(t *testing.T) {
	st := newPullTestStore(t)
	s := newFullContentServer(t, nil)
	s.setArticle("/articles/one", fullContentArticle{Status: http.StatusOK, ContentType: "text/html", Body: articleBody("FIRST-MARKER", 10)})
	item := fullContentItem{
		GUID: "g1", Title: "Item", Link: s.server.URL + "/articles/one",
		Excerpt: "<p>Short excerpt.</p>",
	}
	s.setItems(item)
	feed := createFullContentFeed(t, st, s.server.URL+"/feed.xml", true)
	p := newTestPuller(st, true)

	refreshAndGet(t, p, st, feed.ID)
	if got := s.hitCount("/articles/one"); got != 1 {
		t.Fatalf("first pull article requests = %d, want 1", got)
	}
	firstContent := listItemsByTitle(t, st, feed.ID)["Item"].Content

	s.setArticle("/articles/one", fullContentArticle{Status: http.StatusOK, ContentType: "text/html", Body: articleBody("SECOND-MARKER", 10)})
	refreshAndGet(t, p, st, feed.ID)

	if got := s.hitCount("/articles/one"); got != 1 {
		t.Fatalf("article requests after second pull = %d, want still 1", got)
	}
	if got := listItemsByTitle(t, st, feed.ID)["Item"].Content; got != firstContent {
		t.Fatalf("existing item content changed on second pull: %q", got)
	}
}

func TestPullDoesNotFetchArticlesForDroppedItems(t *testing.T) {
	st := newPullTestStore(t)
	s := newFullContentServer(t, nil)
	s.setArticle("/articles/dropped", fullContentArticle{Status: http.StatusOK, ContentType: "text/html", Body: articleBody("DROPPED-MARKER", 10)})
	s.setItems(fullContentItem{
		GUID: "g1", Title: "Drop me", Link: s.server.URL + "/articles/dropped",
		Excerpt: "<p>Short excerpt.</p>",
	})
	feed := createFullContentFeed(t, st, s.server.URL+"/feed.xml", true)
	if _, err := st.CreateFilterRule(nil, nil, "match", "Drop me", "drop"); err != nil {
		t.Fatalf("create filter rule: %v", err)
	}

	refreshAndGet(t, newTestPuller(st, true), st, feed.ID)

	if got := s.totalHits(); got != 0 {
		t.Fatalf("article requests = %d, want 0 for a dropped item", got)
	}
	if items := listItemsByTitle(t, st, feed.ID); len(items) != 0 {
		t.Fatalf("dropped item was stored: %+v", items)
	}
}

func TestPullSkipsArticlesWithEmptyOrNonHTTPSLinks(t *testing.T) {
	st := newPullTestStore(t)
	s := newFullContentServer(t, nil)
	s.setItems(
		fullContentItem{GUID: "empty", Title: "Empty link", Link: "", Excerpt: "<p>Empty excerpt.</p>"},
		fullContentItem{GUID: "js", Title: "JS link", Link: "javascript:alert(1)", Excerpt: "<p>JS excerpt.</p>"},
	)
	feed := createFullContentFeed(t, st, s.server.URL+"/feed.xml", true)

	refreshAndGet(t, newTestPuller(st, true), st, feed.ID)

	if got := s.totalHits(); got != 0 {
		t.Fatalf("article requests = %d, want 0 for skipped links", got)
	}
	items := listItemsByTitle(t, st, feed.ID)
	if len(items) != 2 {
		t.Fatalf("stored items = %d, want 2", len(items))
	}
}

func TestPullRespectsCancelledContextDuringFullContentFetch(t *testing.T) {
	st := newPullTestStore(t)
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	var articleRequests atomic.Int32
	articleServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		articleRequests.Add(1)
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer articleServer.Close()
	defer close(release)

	s := newFullContentServer(t, nil)
	s.setItems(
		fullContentItem{
			GUID: "g1", Title: "Item", Link: articleServer.URL + "/article",
			Excerpt: "<p>Short excerpt.</p>",
		},
		fullContentItem{
			GUID: "g2", Title: "Item 2", Link: articleServer.URL + "/article2",
			Excerpt: "<p>Second excerpt.</p>",
		},
	)
	feed := createFullContentFeed(t, st, s.server.URL+"/feed.xml", true)

	ctx, cancel := context.WithCancel(context.Background())
	p := newTestPuller(st, true)
	done := make(chan struct{})
	go func() {
		p.pullFeed(ctx, feed)
		close(done)
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("article fetch did not start")
	}
	cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("feed pull did not stop after context cancellation")
	}
	if got := articleRequests.Load(); got != 1 {
		t.Fatalf("article requests = %d, want 1 after cancellation", got)
	}

	// The feed itself was parsed before cancellation, so the items are stored
	// with their feed content rather than blocking on article requests.
	items := listItemsByTitle(t, st, feed.ID)
	if len(items) != 2 {
		t.Fatalf("stored items = %d, want 2", len(items))
	}
	if got := items["Item"].Content; got != "<p>Short excerpt.</p>" {
		t.Fatalf("item content = %q, want the feed excerpt", got)
	}
	if got := items["Item 2"].Content; got != "<p>Second excerpt.</p>" {
		t.Fatalf("second item content = %q, want the feed excerpt", got)
	}
}

func TestFetchExtractedArticleRejectsShorterText(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(articleBody("ARTICLE-MARKER", 10)))
	}))
	defer server.Close()

	client, err := httpc.NewClient(5*time.Second, "", true)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	longExcerpt := strings.Repeat("A long feed excerpt with plenty of words. ", 100)
	_, err = fetchExtractedArticle(context.Background(), client, server.URL+"/article", longExcerpt, true)
	if err == nil || !strings.Contains(err.Error(), "not longer") {
		t.Fatalf("fetchExtractedArticle() error = %v, want the shorter-text rejection", err)
	}
}
