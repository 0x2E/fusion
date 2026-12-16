package pullpolicy

import "testing"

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
