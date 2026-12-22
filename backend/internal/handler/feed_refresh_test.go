package handler

import (
	"bytes"
	"context"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0x2E/fusion/internal/config"
)

type refreshCall struct {
	all     bool
	feedIDs []int64
}

type recordingRefreshPuller struct {
	noopPuller
	calls chan refreshCall
}

func (p *recordingRefreshPuller) RefreshAll(context.Context) (int, error) {
	p.calls <- refreshCall{all: true}
	return 0, nil
}

func (p *recordingRefreshPuller) RefreshFeeds(_ context.Context, feedIDs []int64) (int, error) {
	p.calls <- refreshCall{feedIDs: append([]int64(nil), feedIDs...)}
	return 0, nil
}

type blockingRefreshPuller struct {
	noopPuller
	started chan struct{}
	release chan struct{}
	calls   atomic.Int64
}

func (p *blockingRefreshPuller) RefreshFeeds(ctx context.Context, feedIDs []int64) (int, error) {
	p.calls.Add(1)
	close(p.started)
	select {
	case <-p.release:
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	return len(feedIDs), nil
}

func awaitRefreshCall(t *testing.T, calls <-chan refreshCall) refreshCall {
	t.Helper()
	select {
	case call := <-calls:
		return call
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for puller call")
		return refreshCall{}
	}
}

func newRefreshTestRouter(t *testing.T, puller Puller) http.Handler {
	t.Helper()
	h, _ := newTestHandler(t, &config.Config{PullInterval: 1800}, puller)
	return h.SetupRouter()
}

func TestRefreshAllFeedsWithoutBodyRefreshesAll(t *testing.T) {
	puller := &recordingRefreshPuller{calls: make(chan refreshCall, 4)}
	router := newRefreshTestRouter(t, puller)

	w := performRequest(router, http.MethodPost, "/api/feeds/refresh", nil, nil)
	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", w.Code, w.Body.String())
	}

	call := awaitRefreshCall(t, puller.calls)
	if !call.all || call.feedIDs != nil {
		t.Fatalf("call = %+v, want RefreshAll", call)
	}
}

func TestRefreshFeedsSubsetDispatchesOnlyGivenIDs(t *testing.T) {
	puller := &recordingRefreshPuller{calls: make(chan refreshCall, 4)}
	router := newRefreshTestRouter(t, puller)

	w := performRequest(router, http.MethodPost, "/api/feeds/refresh", mustJSONBody(t, map[string]any{
		"feed_ids": []int64{2, 3},
	}), map[string]string{"Content-Type": "application/json"})
	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", w.Code, w.Body.String())
	}

	call := awaitRefreshCall(t, puller.calls)
	if call.all {
		t.Fatal("expected RefreshFeeds, got RefreshAll")
	}
	if !reflect.DeepEqual(call.feedIDs, []int64{2, 3}) {
		t.Fatalf("feed ids = %v, want [2 3]", call.feedIDs)
	}
}

func TestRefreshFeedsRejectsEmptyOrInvalidBody(t *testing.T) {
	t.Run("empty feed_ids", func(t *testing.T) {
		puller := &recordingRefreshPuller{calls: make(chan refreshCall, 4)}
		router := newRefreshTestRouter(t, puller)

		w := performRequest(router, http.MethodPost, "/api/feeds/refresh", mustJSONBody(t, map[string]any{
			"feed_ids": []int64{},
		}), map[string]string{"Content-Type": "application/json"})
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
		}
		if got := decodeErrorBody(t, w.Body.Bytes()); got != "feed_ids must not be empty" {
			t.Fatalf("error = %q, want %q", got, "feed_ids must not be empty")
		}
		select {
		case call := <-puller.calls:
			t.Fatalf("unexpected puller call: %+v", call)
		default:
		}
	})

	t.Run("malformed body", func(t *testing.T) {
		puller := &recordingRefreshPuller{calls: make(chan refreshCall, 4)}
		router := newRefreshTestRouter(t, puller)

		w := performRequest(router, http.MethodPost, "/api/feeds/refresh", strings.NewReader("{"), map[string]string{
			"Content-Type": "application/json",
		})
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
		}
	})
}

func TestRefreshSubsetWhileBusyIsNotSilentlyDropped(t *testing.T) {
	puller := &blockingRefreshPuller{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(puller.release) }) }
	t.Cleanup(release)

	h, _ := newTestHandler(t, &config.Config{PullInterval: 1800}, puller)
	router := h.SetupRouter()

	body := func() *bytes.Reader {
		return mustJSONBody(t, map[string]any{"feed_ids": []int64{1}})
	}

	w := performRequest(router, http.MethodPost, "/api/feeds/refresh", body(), map[string]string{"Content-Type": "application/json"})
	if w.Code != http.StatusAccepted {
		t.Fatalf("first subset refresh: expected 202, got %d: %s", w.Code, w.Body.String())
	}
	select {
	case <-puller.started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for subset refresh to start")
	}

	w = performRequest(router, http.MethodPost, "/api/feeds/refresh", body(), map[string]string{"Content-Type": "application/json"})
	if w.Code != http.StatusConflict {
		t.Fatalf("overlapping subset refresh: expected 409, got %d: %s", w.Code, w.Body.String())
	}
	if got := decodeErrorBody(t, w.Body.Bytes()); got != "refresh already in progress" {
		t.Fatalf("error = %q, want %q", got, "refresh already in progress")
	}

	// Refresh-all keeps its existing coalescing behavior while a refresh runs.
	w = performRequest(router, http.MethodPost, "/api/feeds/refresh", nil, nil)
	if w.Code != http.StatusAccepted {
		t.Fatalf("refresh-all while busy: expected 202, got %d: %s", w.Code, w.Body.String())
	}

	release()
	deadline := time.Now().Add(2 * time.Second)
	for {
		h.refreshAllMu.Lock()
		running := h.refreshAllRunning
		h.refreshAllMu.Unlock()
		if !running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("refresh guard did not clear after subset refresh finished")
		}
		time.Sleep(time.Millisecond)
	}
	if got := puller.calls.Load(); got != 1 {
		t.Fatalf("subset puller calls = %d, want 1", got)
	}
}

func TestRefreshAllRunGuard(t *testing.T) {
	h := &Handler{}

	if !h.tryStartRefreshAll() {
		t.Fatal("expected first refresh-all start to succeed")
	}
	if h.tryStartRefreshAll() {
		t.Fatal("expected second refresh-all start to be rejected")
	}

	h.finishRefreshAll()

	if !h.tryStartRefreshAll() {
		t.Fatal("expected refresh-all to be allowed after finish")
	}
}
