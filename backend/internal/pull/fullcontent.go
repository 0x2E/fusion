package pull

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"codeberg.org/readeck/go-readability/v2"
	"github.com/0x2E/fusion/internal/model"
	"github.com/0x2E/fusion/internal/pkg/httpc"
	"github.com/0x2E/fusion/internal/store"
)

var (
	scriptStyleTagPattern = regexp.MustCompile(`(?is)<(script|style)\b[^>]*>.*?</(script|style)>`)
	htmlTagPattern        = regexp.MustCompile(`<[^>]*>`)
)

// visibleTextLength approximates the readable text of an HTML fragment. The
// feed excerpt and the extracted article are compared by text rather than
// bytes because markup, entities and whitespace differ between the two.
func visibleTextLength(markup string) int {
	text := scriptStyleTagPattern.ReplaceAllString(markup, " ")
	text = htmlTagPattern.ReplaceAllString(text, " ")
	text = html.UnescapeString(text)
	return utf8.RuneCountInString(strings.Join(strings.Fields(text), " "))
}

// fillFullContent replaces the content of new items eligible for full-content
// fetching with the extracted article. Existing rows are never refetched, and
// any per-article failure leaves the feed content untouched without failing
// the feed pull.
func (p *Puller) fillFullContent(ctx context.Context, feed *model.Feed, inputs []store.BatchCreateItemInput) {
	if !feed.FetchFullContent || len(inputs) == 0 {
		return
	}

	guids := make([]string, len(inputs))
	for i := range inputs {
		guids[i] = inputs[i].GUID
	}
	existing, err := p.store.ExistingItemGUIDs(feed.ID, guids)
	if err != nil {
		slog.Warn("failed to check existing items for full content", "feed_id", feed.ID, "error", err)
		return
	}

	client, err := httpc.NewClient(p.timeout, feed.Proxy, p.config.AllowPrivateFeeds)
	if err != nil {
		slog.Warn("failed to create full content client", "feed_id", feed.ID, "error", err)
		return
	}

	candidates := make([]int, 0, len(inputs))
	for i := range inputs {
		if existing[inputs[i].GUID] {
			continue
		}
		if !isHTTPURL(inputs[i].Link) {
			continue
		}
		candidates = append(candidates, i)
	}

	// Articles are fetched one at a time like Miniflux and FreshRSS so a large
	// batch cannot flood the origin. Article fetches ignore the caller's
	// deadline: a manual or initial refresh bounds the whole pull with
	// PullTimeout, but cutting a sequential article batch there would leave a
	// large first pull as excerpts. Each request is still bounded by the HTTP
	// client timeout.
	articleCtx, cancel := articleFetchContext(ctx)
	defer cancel()

	for _, idx := range candidates {
		if articleCtx.Err() != nil {
			return
		}
		item := &inputs[idx]
		content, err := fetchExtractedArticle(articleCtx, client, item.Link, item.Content, p.config.AllowPrivateFeeds)
		if err != nil {
			slog.Warn("full content not applied", "feed_id", feed.ID, "item_guid", item.GUID, "link", item.Link, "error", err)
			if articleCtx.Err() != nil {
				return
			}
			continue
		}
		item.Content = content
	}
}

// articleFetchContext returns a context for article requests that keeps the
// caller's cancellation (explicit cancel or process shutdown) but drops its
// deadline, so a refresh timeout bounds the feed fetch without aborting the
// article batch. context.AfterFunc fires on any parent completion, so the error
// check distinguishes cancellation from a deadline that expired early.
func articleFetchContext(ctx context.Context) (context.Context, context.CancelFunc) {
	articleCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	if errors.Is(ctx.Err(), context.Canceled) {
		cancel()
		return articleCtx, cancel
	}
	stop := context.AfterFunc(ctx, func() {
		if errors.Is(ctx.Err(), context.Canceled) {
			cancel()
		}
	})
	return articleCtx, func() {
		stop()
		cancel()
	}
}

func isHTTPURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return strings.EqualFold(parsed.Scheme, "http") || strings.EqualFold(parsed.Scheme, "https")
}

func fetchExtractedArticle(ctx context.Context, client *http.Client, link, feedContent string, allowPrivate bool) (string, error) {
	link = strings.TrimSpace(link)
	parsedURL, err := url.Parse(link)
	if err != nil {
		return "", fmt.Errorf("parse article url: %w", err)
	}
	if err := httpc.ValidateRequestURL(ctx, link, allowPrivate); err != nil {
		return "", fmt.Errorf("validate article url: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return "", fmt.Errorf("create article request: %w", err)
	}
	httpc.SetDefaultHeaders(req)

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch article: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	contentType := resp.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil || (mediaType != "text/html" && mediaType != "application/xhtml+xml") {
		return "", fmt.Errorf("not an HTML response: %q", contentType)
	}

	article, err := readability.FromReader(resp.Body, parsedURL)
	if err != nil {
		return "", fmt.Errorf("extract article: %w", err)
	}
	var rendered strings.Builder
	if err := article.RenderHTML(&rendered); err != nil {
		return "", fmt.Errorf("render article: %w", err)
	}

	extracted := rendered.String()
	if visibleTextLength(extracted) <= visibleTextLength(feedContent) {
		return "", errors.New("extracted text is not longer than feed content")
	}
	return extracted, nil
}
