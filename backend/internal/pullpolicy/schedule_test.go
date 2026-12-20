package pullpolicy

import (
	"math"
	"strconv"
	"testing"
)

func TestComputeNextCheckAtPicksStrictestDelay(t *testing.T) {
	now := int64(1000)
	got := ComputeNextCheckAt(
		now,
		60,
		86400,
		2,
		1120,
		"public, max-age=300",
		1250,
	)

	// max(now+interval=1060, retry_after=1120, expires=1250, backoff=1194, cache=1300)
	want := int64(1300)
	if got != want {
		t.Fatalf("ComputeNextCheckAt() = %d, want %d", got, want)
	}
}

func TestComputeNextCheckAtBackoffCapped(t *testing.T) {
	now := int64(200)
	got := ComputeNextCheckAt(
		now,
		60,
		500,
		20,
		0,
		"",
		0,
	)

	want := now + 500
	if got != want {
		t.Fatalf("ComputeNextCheckAt() = %d, want %d", got, want)
	}
}

// Large failure counts push the float64 backoff past int64 range; the result
// must clamp to the max backoff instead of wrapping to a negative value (which
// would silently drop the feed back to its base interval).
func TestBackoffClampsWhenFailuresOverflowInt64(t *testing.T) {
	const (
		now         = int64(1_000_000)
		interval    = int64(1800)
		maxBackoff  = int64(48 * 3600)
		overflowMin = 62 // 1800 * 1.8^62 > math.MaxInt64
	)

	failures := []int64{overflowMin, 100, 1000, math.MaxInt64}
	for _, f := range failures {
		t.Run(strconv.FormatInt(f, 10), func(t *testing.T) {
			if got := calculateBackoffSeconds(interval, f, maxBackoff); got != maxBackoff {
				t.Fatalf("calculateBackoffSeconds(failures=%d) = %d, want %d", f, got, maxBackoff)
			}

			got := ComputeNextCheckAt(now, interval, maxBackoff, f, 0, "", 0)
			if want := now + maxBackoff; got != want {
				t.Fatalf("ComputeNextCheckAt(failures=%d) = %d, want %d", f, got, want)
			}
		})
	}
}

func TestComputeNextCheckAtSuccessBranchCappedByGlobalMax(t *testing.T) {
	now := int64(1000)
	got := ComputeNextCheckAt(
		now,
		60,
		120,
		0,
		0,
		"public, max-age=600",
		0,
	)

	want := now + 120
	if got != want {
		t.Fatalf("ComputeNextCheckAt() = %d, want %d", got, want)
	}
}

func TestComputeNextCheckAtRetryAfterCappedByGlobalMax(t *testing.T) {
	now := int64(2000)
	got := ComputeNextCheckAt(
		now,
		60,
		300,
		0,
		now+3600,
		"",
		0,
	)

	want := now + 300
	if got != want {
		t.Fatalf("ComputeNextCheckAt() = %d, want %d", got, want)
	}
}

func TestComputeNextCheckAtUsesSafeDefaults(t *testing.T) {
	now := int64(123)
	got := ComputeNextCheckAt(
		now,
		0,
		0,
		0,
		0,
		"",
		0,
	)

	want := now + 1
	if got != want {
		t.Fatalf("ComputeNextCheckAt() = %d, want %d", got, want)
	}
}

func TestParseCacheControlMaxAgeSeconds(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  int64
	}{
		{name: "normal", input: "public, max-age=600", want: 600},
		{name: "uppercase", input: "MAX-AGE=120", want: 120},
		{name: "invalid", input: "max-age=abc", want: 0},
		{name: "missing", input: "no-store", want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseCacheControlMaxAgeSeconds(tt.input)
			if got != tt.want {
				t.Fatalf("parseCacheControlMaxAgeSeconds(%q) = %d, want %d", tt.input, got, tt.want)
			}
		})
	}
}

func TestCalculateBackoffSeconds(t *testing.T) {
	tests := []struct {
		name                           string
		interval, failures, maxBackoff int64
		want                           int64
	}{
		{name: "no failures means no backoff", interval: 60, failures: 0, maxBackoff: 1000, want: 0},
		{name: "negative failures means no backoff", interval: 60, failures: -3, maxBackoff: 1000, want: 0},
		{name: "first failure scales the interval", interval: 100, failures: 1, maxBackoff: 100000, want: 180},
		{name: "grows geometrically", interval: 100, failures: 2, maxBackoff: 100000, want: 324},
		{name: "capped by the maximum", interval: 100, failures: 30, maxBackoff: 500, want: 500},
		{name: "interval already at the cap", interval: 500, failures: 1, maxBackoff: 500, want: 500},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := calculateBackoffSeconds(tt.interval, tt.failures, tt.maxBackoff); got != tt.want {
				t.Fatalf("calculateBackoffSeconds(%d, %d, %d) = %d, want %d", tt.interval, tt.failures, tt.maxBackoff, got, tt.want)
			}
		})
	}
}

func FuzzCalculateBackoffSeconds(f *testing.F) {
	for _, seed := range [][3]int64{
		{1800, 1, 604800},
		{1800, 0, 604800},
		{1, 1 << 40, 10},
		{math.MaxInt64, math.MaxInt64, math.MaxInt64},
		{math.MaxInt64, 5, 1},
		{math.MinInt64, math.MinInt64, math.MaxInt64},
		{-1, 3, 100},
		{60, 5, 0},
		{60, 5, -7},
	} {
		f.Add(seed[0], seed[1], seed[2])
	}

	f.Fuzz(func(t *testing.T, interval, failures, maxBackoff int64) {
		got := calculateBackoffSeconds(interval, failures, maxBackoff)

		// ComputeNextCheckAt raises a non-positive interval to 1 before it calls
		// calculateBackoffSeconds, so only positive intervals are in the
		// function's domain: interval 0 with an overflowing failure count
		// yields 0*Inf = NaN, which converts to a negative int64.
		if got < 0 && interval > 0 && maxBackoff > 0 {
			t.Fatalf("calculateBackoffSeconds(%d, %d, %d) = %d, want >= 0", interval, failures, maxBackoff, got)
		}
		if maxBackoff > 0 && got > maxBackoff {
			t.Fatalf("calculateBackoffSeconds(%d, %d, %d) = %d, exceeds the maximum", interval, failures, maxBackoff, got)
		}
		if failures <= 0 && got != 0 {
			t.Fatalf("calculateBackoffSeconds(%d, %d, %d) = %d, want 0 without failures", interval, failures, maxBackoff, got)
		}

		// ComputeNextCheckAt is the exported consumer: whatever the inputs, a
		// positive cap must bound the delay it schedules.
		const now = int64(1_000_000)
		if interval > 0 && interval < 1<<40 && maxBackoff > 0 && maxBackoff < 1<<40 {
			next := ComputeNextCheckAt(now, interval, maxBackoff, failures, 0, "", 0)
			if next < now || next-now > maxBackoff {
				t.Fatalf("ComputeNextCheckAt(interval=%d, failures=%d, max=%d) = now%+d, want within [0, %d]",
					interval, failures, maxBackoff, next-now, maxBackoff)
			}
		}
	})
}
