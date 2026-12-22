package pull

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/0x2E/fusion/internal/config"
	"github.com/0x2E/fusion/internal/filter"
	"github.com/0x2E/fusion/internal/model"
	"github.com/0x2E/fusion/internal/pullpolicy"
	"github.com/0x2E/fusion/internal/store"
	"golang.org/x/sync/semaphore"
)

// minScheduleDelay bounds the scheduler sleep so a stale next_check_at (e.g.
// after a failed fetch-state write) cannot spin the loop hot.
const minScheduleDelay = time.Second

type Puller struct {
	store       *store.Store
	config      *config.Config
	interval    time.Duration
	timeout     time.Duration
	maxBackoff  time.Duration
	concurrency *semaphore.Weighted
	wake        chan struct{}

	pullsMu sync.Mutex
	pulls   map[int64]*pullCall
}

// pullCall tracks one in-flight pull of a feed so concurrent callers (scheduled,
// initial, manual, refresh-all) join it instead of starting another pull.
type pullCall struct {
	done chan struct{}
	err  error
}

func (p *Puller) effectiveInterval(feed *model.Feed) time.Duration {
	if feed.RefreshIntervalSeconds != nil && *feed.RefreshIntervalSeconds > 0 {
		return time.Duration(*feed.RefreshIntervalSeconds) * time.Second
	}
	return p.interval
}

func New(st *store.Store, cfg *config.Config) *Puller {
	return &Puller{
		store:       st,
		config:      cfg,
		interval:    time.Duration(cfg.PullInterval) * time.Second,
		timeout:     time.Duration(cfg.PullTimeout) * time.Second,
		maxBackoff:  time.Duration(cfg.PullMaxBackoff) * time.Second,
		concurrency: semaphore.NewWeighted(int64(cfg.PullConcurrency)),
		wake:        make(chan struct{}, 1),
	}
}

// Wake prompts the scheduler to re-evaluate due feeds immediately. HTTP
// handlers call it after feed mutations (create/update/delete) so interval
// changes take effect without waiting out the previous sleep.
func (p *Puller) Wake() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// Start runs the pull scheduler until the context is cancelled. Each pass
// pulls the feeds that are due (per their next_check_at), then sleeps until
// the earliest next due time, or until Wake fires.
func (p *Puller) Start(ctx context.Context) error {
	slog.Info("pull service started", "interval", p.interval, "timeout", p.timeout, "concurrency", p.config.PullConcurrency)

	for {
		dispatched := p.pullDue(ctx)

		timer := time.NewTimer(p.scheduleDelay(dispatched > 0))
		select {
		case <-ctx.Done():
			timer.Stop()
			slog.Info("pull service stopping")
			return ctx.Err()
		case <-timer.C:
		case <-p.wake:
			timer.Stop()
		}
	}
}

// scheduleDelay returns how long the scheduler can sleep before any feed is
// due again, based on the fetch state persisted by the last pull. The sleep
// is capped at the global interval so a stale next_check_at (missed wake,
// host suspend, NTP step) delays re-evaluation by at most one interval.
func (p *Puller) scheduleDelay(dispatched bool) time.Duration {
	next, ok, err := p.store.NextWakeTime()
	if err != nil || !ok {
		if err != nil {
			slog.Error("failed to compute next wake time", "error", err)
		}
		// No non-suspended feeds; re-check after the global interval.
		return p.interval
	}
	if dispatched && next <= time.Now().Unix() {
		// Feeds were pulled this pass but the earliest due time is still in
		// the past: their fetch-state persist failed. Retry after the global
		// interval instead of hammering origins every second.
		return p.interval
	}
	delay := time.Until(time.Unix(next, 0))
	if delay < minScheduleDelay {
		return minScheduleDelay
	}
	if delay > p.interval {
		return p.interval
	}
	return delay
}

// pullDue fetches the feeds whose next_check_at has passed, concurrently with
// semaphore limiting. It returns how many feeds were dispatched.
func (p *Puller) pullDue(ctx context.Context) int {
	now := time.Now().Unix()
	feeds, err := p.store.ListDueFeeds(now)
	if err != nil {
		slog.Error("failed to list due feeds", "error", err)
		return 0
	}

	count, _ := p.dispatchFeeds(ctx, feeds)
	return count
}

// pullFeed fetches single feed and saves new items.
func (p *Puller) pullFeed(ctx context.Context, feed *model.Feed) {
	slog.Debug("pulling feed", "feed_id", feed.ID, "feed_name", feed.Name)

	result, err := FetchAndParse(ctx, feed, p.timeout, p.config.AllowPrivateFeeds)
	checkedAt := time.Now().Unix()
	if err != nil {
		httpStatus := 0
		retryAfterUntil := int64(0)
		if result != nil {
			httpStatus = result.HTTPStatus
			retryAfterUntil = result.RetryAfterUntil
		}

		if err := p.store.UpdateFeedFetchFailure(feed.ID, store.UpdateFeedFetchFailureParams{
			CheckedAt:       checkedAt,
			HTTPStatus:      httpStatus,
			LastError:       err.Error(),
			RetryAfterUntil: retryAfterUntil,
			IntervalSeconds: int64(p.effectiveInterval(feed).Seconds()),
			MaxBackoff:      int64(p.maxBackoff.Seconds()),
		}); err != nil {
			slog.Error("failed to record failure", "feed_id", feed.ID, "error", err)
		}

		slog.Warn("failed to fetch feed", "feed_id", feed.ID, "feed_name", feed.Name, "status", httpStatus, "error", err)
		return
	}

	if result.NotModified {
		etag := result.ETag
		// Some servers reply 304 without echoing validators; keep the previous
		// ones so future conditional requests remain effective.
		if strings.TrimSpace(etag) == "" {
			etag = feed.FetchState.ETag
		}

		lastModified := result.LastModified
		if strings.TrimSpace(lastModified) == "" {
			lastModified = feed.FetchState.LastModified
		}

		cacheControl := result.CacheControl
		if strings.TrimSpace(cacheControl) == "" {
			cacheControl = feed.FetchState.CacheControl
		}

		expiresAt := result.ExpiresAt
		if expiresAt == 0 {
			expiresAt = feed.FetchState.ExpiresAt
		}

		nextCheckAt := pullpolicy.ComputeNextCheckAt(
			checkedAt,
			int64(p.effectiveInterval(feed).Seconds()),
			int64(p.maxBackoff.Seconds()),
			0,
			result.RetryAfterUntil,
			cacheControl,
			expiresAt,
		)

		if err := p.store.UpdateFeedFetchSuccess(feed.ID, store.UpdateFeedFetchSuccessParams{
			CheckedAt:       checkedAt,
			HTTPStatus:      result.HTTPStatus,
			ETag:            etag,
			LastModified:    lastModified,
			CacheControl:    cacheControl,
			ExpiresAt:       expiresAt,
			RetryAfterUntil: result.RetryAfterUntil,
			NextCheckAt:     nextCheckAt,
		}); err != nil {
			slog.Error("failed to persist not-modified state", "feed_id", feed.ID, "error", err)
			return
		}

		slog.Debug("feed not modified", "feed_id", feed.ID, "feed_name", feed.Name)
		return
	}

	nextCheckAt := pullpolicy.ComputeNextCheckAt(
		checkedAt,
		int64(p.effectiveInterval(feed).Seconds()),
		int64(p.maxBackoff.Seconds()),
		0,
		result.RetryAfterUntil,
		result.CacheControl,
		result.ExpiresAt,
	)

	rules := p.loadFilterRules(feed)
	inputs := make([]store.BatchCreateItemInput, 0, len(result.Items))
	for _, item := range result.Items {
		outcome := filter.Evaluate(rules, item.Title)
		if outcome.Drop {
			continue
		}
		inputs = append(inputs, store.BatchCreateItemInput{
			GUID:     item.GUID,
			Title:    item.Title,
			Link:     item.Link,
			Content:  item.Content,
			PubDate:  item.PubDate,
			Read:     outcome.Read,
			Bookmark: outcome.Bookmark,
		})
	}

	p.fillFullContent(ctx, feed, inputs)

	newCount, err := p.store.BatchCreateItemsIgnore(feed.ID, inputs)
	if err != nil {
		slog.Error("failed to batch create items", "feed_id", feed.ID, "error", err)
		// Record a fetch failure, not a success: keeping the response's
		// ETag/Last-Modified would let a later 304 skip these unsaved items.
		if err := p.store.UpdateFeedFetchFailure(feed.ID, store.UpdateFeedFetchFailureParams{
			CheckedAt:       checkedAt,
			HTTPStatus:      result.HTTPStatus,
			LastError:       fmt.Sprintf("save items: %v", err),
			RetryAfterUntil: result.RetryAfterUntil,
			IntervalSeconds: int64(p.effectiveInterval(feed).Seconds()),
			MaxBackoff:      int64(p.maxBackoff.Seconds()),
		}); err != nil {
			slog.Error("failed to record failure", "feed_id", feed.ID, "error", err)
		}
		return
	}

	if err := p.store.UpdateFeedFetchSuccess(feed.ID, store.UpdateFeedFetchSuccessParams{
		CheckedAt:       checkedAt,
		HTTPStatus:      result.HTTPStatus,
		ETag:            result.ETag,
		LastModified:    result.LastModified,
		CacheControl:    result.CacheControl,
		ExpiresAt:       result.ExpiresAt,
		RetryAfterUntil: result.RetryAfterUntil,
		NextCheckAt:     nextCheckAt,
	}); err != nil {
		slog.Error("failed to update fetch state", "feed_id", feed.ID, "error", err)
		return
	}

	if strings.TrimSpace(feed.SiteURL) == "" && result.SiteURL != "" {
		if err := p.store.UpdateFeedSiteURLIfEmpty(feed.ID, result.SiteURL); err != nil {
			slog.Warn("failed to auto-fill site_url", "feed_id", feed.ID, "site_url", result.SiteURL, "error", err)
		}
	}

	if strings.TrimSpace(feed.Name) == "" || strings.TrimSpace(feed.Name) == strings.TrimSpace(feed.Link) {
		if err := p.store.UpdateFeedNameIfDefault(feed.ID, result.FeedTitle, feed.Link); err != nil {
			slog.Warn("failed to auto-fill feed name", "feed_id", feed.ID, "title", result.FeedTitle, "error", err)
		}
	}

	slog.Info("feed pulled successfully", "feed_id", feed.ID, "feed_name", feed.Name, "new_items", newCount)
}

// loadFilterRules returns the compiled rules covering the feed, resolved once
// per pull so a feed can never be judged by two rule snapshots in one refresh.
// A rule-loading or compile error must not stop the pull: log it and store the
// items without rules. Rules are validated before they are saved, so this can
// only be defensive (a corrupted database row).
func (p *Puller) loadFilterRules(feed *model.Feed) []filter.Rule {
	rules, err := p.store.ListFilterRules()
	if err != nil {
		slog.Error("failed to load filter rules", "feed_id", feed.ID, "error", err)
		return nil
	}
	compiled, err := filter.CompileAll(rules)
	if err != nil {
		slog.Error("failed to compile filter rules", "feed_id", feed.ID, "error", err)
		return nil
	}
	return filter.Resolve(compiled, feed.ID, feed.GroupID)
}

// RefreshAll triggers refresh for all non-suspended feeds and waits until all
// started refresh jobs have completed. It bypasses backoff/interval skip logic.
// Concurrency is controlled by the same semaphore as periodic pulls.
func (p *Puller) RefreshAll(ctx context.Context) (int, error) {
	feeds, err := p.store.ListFeeds()
	if err != nil {
		return 0, fmt.Errorf("list feeds: %w", err)
	}

	activeFeeds := make([]*model.Feed, 0, len(feeds))
	for _, feed := range feeds {
		if !feed.Suspended {
			activeFeeds = append(activeFeeds, feed)
		}
	}

	count, err := p.dispatchFeeds(ctx, activeFeeds)
	if err != nil {
		return count, err
	}

	p.Wake()
	return count, nil
}

// dispatchFeeds starts pulls for the given feeds, bounded by the concurrency
// semaphore. A feed that is already being pulled is not pulled again; the
// caller waits for that in-flight pull instead. Waiters never acquire a
// semaphore slot, so they cannot deadlock against the pull they wait on.
func (p *Puller) dispatchFeeds(ctx context.Context, feeds []*model.Feed) (int, error) {
	count := 0
	var wg sync.WaitGroup
	errs := make(chan error, len(feeds))

	for _, feed := range feeds {
		call, leader := p.beginPull(feed.ID)
		if !leader {
			count++
			wg.Add(1)
			go func(f *model.Feed, c *pullCall) {
				defer wg.Done()
				if err := waitPull(f.ID, c); err != nil {
					errs <- err
				}
			}(feed, call)
			continue
		}

		if err := p.concurrency.Acquire(ctx, 1); err != nil {
			p.finishPull(feed.ID, call, err)
			errs <- err
			break
		}

		count++
		wg.Add(1)
		go func(f *model.Feed, c *pullCall) {
			defer wg.Done()
			defer p.finishPull(f.ID, c, nil)
			defer p.concurrency.Release(1)
			p.pullFeed(ctx, f)
		}(feed, call)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		return count, err
	}
	return count, nil
}

// beginPull returns the in-flight pull for feedID, registering a new one when
// leader is true. Only the leader may run the pull and must call finishPull.
func (p *Puller) beginPull(feedID int64) (call *pullCall, leader bool) {
	p.pullsMu.Lock()
	defer p.pullsMu.Unlock()

	if p.pulls == nil {
		p.pulls = make(map[int64]*pullCall)
	}
	if existing, ok := p.pulls[feedID]; ok {
		return existing, false
	}
	call = &pullCall{done: make(chan struct{})}
	p.pulls[feedID] = call
	return call, true
}

// finishPull removes the in-flight pull and wakes all waiters with its error.
func (p *Puller) finishPull(feedID int64, call *pullCall, err error) {
	p.pullsMu.Lock()
	delete(p.pulls, feedID)
	call.err = err
	close(call.done)
	p.pullsMu.Unlock()
}

func waitPull(feedID int64, call *pullCall) error {
	slog.Debug("feed pull already in flight, waiting", "feed_id", feedID)
	<-call.done
	return call.err
}

// RefreshFeed manually triggers refresh for specific feed (bypasses skip logic).
// Used by HTTP handler for manual refresh requests.
func (p *Puller) RefreshFeed(ctx context.Context, feedID int64) error {
	feed, err := p.store.GetFeed(feedID)
	if err != nil {
		return fmt.Errorf("get feed: %w", err)
	}

	call, leader := p.beginPull(feed.ID)
	if !leader {
		if err := waitPull(feed.ID, call); err != nil {
			return err
		}
		p.Wake()
		return nil
	}

	if err := p.concurrency.Acquire(ctx, 1); err != nil {
		p.finishPull(feed.ID, call, err)
		return err
	}
	defer p.concurrency.Release(1)
	defer p.finishPull(feed.ID, call, nil)

	p.pullFeed(ctx, feed)
	// Manual refresh rewrites next_check_at (possibly earlier than the
	// sleeping timer's deadline); every writer outside pullDue must wake.
	p.Wake()
	return nil
}
