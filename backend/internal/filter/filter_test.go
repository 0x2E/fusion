package filter

import (
	"strings"
	"testing"

	"github.com/0x2E/fusion/internal/model"
)

func mustCompile(t *testing.T, feedID, groupID *int64, mode, action, pattern string) Rule {
	t.Helper()

	rule, err := Compile(&model.FilterRule{
		FeedID:  feedID,
		GroupID: groupID,
		Mode:    mode,
		Action:  action,
		Pattern: pattern,
	})
	if err != nil {
		t.Fatalf("Compile(%q): %v", pattern, err)
	}
	return *rule
}

func int64Ptr(v int64) *int64 {
	return &v
}

func TestHits(t *testing.T) {
	tests := []struct {
		name    string
		mode    string
		pattern string
		title   string
		want    bool
	}{
		{name: "match hits matching title", mode: ModeMatch, pattern: "rust", title: "Learning Rust", want: true},
		{name: "match ignores case", mode: ModeMatch, pattern: "RUST", title: "learning rust", want: true},
		{name: "match misses other title", mode: ModeMatch, pattern: "rust", title: "Learning Go", want: false},
		{name: "not_match hits non-matching title", mode: ModeNotMatch, pattern: "rust", title: "Learning Go", want: true},
		{name: "not_match misses matching title", mode: ModeNotMatch, pattern: "rust", title: "Learning Rust", want: false},
		{name: "not_match ignores case", mode: ModeNotMatch, pattern: "RUST", title: "learning rust", want: false},
		{name: "plain keyword is a valid pattern", mode: ModeMatch, pattern: "ai", title: "AI weekly", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rule := mustCompile(t, nil, nil, tt.mode, ActionRead, tt.pattern)
			if got := Hits(rule, tt.title); got != tt.want {
				t.Fatalf("Hits(%q, %q) = %v, want %v", tt.pattern, tt.title, got, tt.want)
			}
		})
	}
}

func TestEvaluatePrecedence(t *testing.T) {
	read := mustCompile(t, nil, nil, ModeMatch, ActionRead, "rust")
	bookmark := mustCompile(t, nil, nil, ModeMatch, ActionBookmark, "rust")
	drop := mustCompile(t, nil, nil, ModeMatch, ActionDrop, "rust")
	other := mustCompile(t, nil, nil, ModeMatch, ActionDrop, "python")

	tests := []struct {
		name         string
		rules        []Rule
		title        string
		wantRead     bool
		wantBookmark bool
		wantDrop     bool
	}{
		{
			name:     "no rule hits",
			rules:    []Rule{read, bookmark, drop},
			title:    "Learning Go",
			wantDrop: false,
		},
		{
			name:     "read only",
			rules:    []Rule{read},
			title:    "Learning Rust",
			wantRead: true,
		},
		{
			name:     "drop only",
			rules:    []Rule{drop},
			title:    "Learning Rust",
			wantDrop: true,
		},
		{
			name:         "bookmark beats drop",
			rules:        []Rule{drop, bookmark},
			title:        "Learning Rust",
			wantBookmark: true,
		},
		{
			name:         "read and bookmark together",
			rules:        []Rule{read, bookmark},
			title:        "Learning Rust",
			wantRead:     true,
			wantBookmark: true,
		},
		{
			name:     "read does not save a dropped article",
			rules:    []Rule{read, drop},
			title:    "Learning Rust",
			wantRead: true,
			wantDrop: true,
		},
		{
			name:     "non-hitting drop rule is ignored",
			rules:    []Rule{other},
			title:    "Learning Rust",
			wantDrop: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Evaluate(tt.rules, tt.title)
			if got.Read != tt.wantRead || got.Bookmark != tt.wantBookmark || got.Drop != tt.wantDrop {
				t.Fatalf("Evaluate(%q) = %+v, want read=%v bookmark=%v drop=%v",
					tt.title, got, tt.wantRead, tt.wantBookmark, tt.wantDrop)
			}
		})
	}
}

func TestResolveScope(t *testing.T) {
	all := mustCompile(t, nil, nil, ModeMatch, ActionRead, "all")
	group2 := mustCompile(t, nil, int64Ptr(2), ModeMatch, ActionRead, "group2")
	group3 := mustCompile(t, nil, int64Ptr(3), ModeMatch, ActionRead, "group3")
	feed10 := mustCompile(t, int64Ptr(10), nil, ModeMatch, ActionRead, "feed10")
	feed11 := mustCompile(t, int64Ptr(11), nil, ModeMatch, ActionRead, "feed11")

	scoped := Resolve([]Rule{all, group2, group3, feed10, feed11}, 10, 2)
	if len(scoped) != 3 {
		t.Fatalf("Resolve returned %d rules, want 3", len(scoped))
	}
	// Resolve preserves the input order: all-feeds, then group, then feed.
	wantPatterns := []string{"all", "group2", "feed10"}
	for i, want := range wantPatterns {
		if got := scoped[i].pattern.String(); got != "(?i)"+want {
			t.Errorf("rule %d = %q, want pattern %q", i, got, want)
		}
	}

	if got := Resolve(nil, 10, 2); len(got) != 0 {
		t.Fatalf("Resolve(nil) returned %d rules, want 0", len(got))
	}
}

func TestValidatePattern(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		want    string
		wantErr bool
	}{
		{name: "trims surrounding whitespace", pattern: "  rust  ", want: "rust"},
		{name: "empty", pattern: "", wantErr: true},
		{name: "whitespace only", pattern: "   ", wantErr: true},
		{name: "invalid regex", pattern: "(", wantErr: true},
		{name: "too long", pattern: strings.Repeat("a", MaxPatternBytes+1), wantErr: true},
		{name: "at the limit", pattern: strings.Repeat("a", MaxPatternBytes), want: strings.Repeat("a", MaxPatternBytes)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ValidatePattern(tt.pattern)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ValidatePattern(%q) succeeded, want error", tt.pattern)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidatePattern(%q): %v", tt.pattern, err)
			}
			if got != tt.want {
				t.Fatalf("ValidatePattern(%q) = %q, want %q", tt.pattern, got, tt.want)
			}
		})
	}
}

func TestCompileRejectsInvalidRules(t *testing.T) {
	if _, err := Compile(&model.FilterRule{Mode: "sometimes", Action: ActionRead, Pattern: "x"}); err == nil {
		t.Error("Compile accepted an unknown mode")
	}
	if _, err := Compile(&model.FilterRule{Mode: ModeMatch, Action: "archive", Pattern: "x"}); err == nil {
		t.Error("Compile accepted an unknown action")
	}
	if _, err := Compile(&model.FilterRule{Mode: ModeMatch, Action: ActionRead, Pattern: "("}); err == nil {
		t.Error("Compile accepted an invalid pattern")
	}
}

func TestPatternErrorsReferToUserText(t *testing.T) {
	const pattern = "(foo"

	assertInvalidPatternError := func(t *testing.T, err error) {
		t.Helper()
		if err == nil {
			t.Fatal("expected an error for an invalid pattern")
		}
		msg := err.Error()
		if !strings.HasPrefix(msg, "invalid pattern: ") {
			t.Errorf("error %q does not start with %q", msg, "invalid pattern: ")
		}
		if strings.Contains(msg, "(?i)") {
			t.Errorf("error %q leaks the internal (?i) prefix", msg)
		}
		if !strings.Contains(msg, pattern) {
			t.Errorf("error %q does not mention the user pattern %q", msg, pattern)
		}
	}

	t.Run("validate", func(t *testing.T) {
		_, err := ValidatePattern(pattern)
		assertInvalidPatternError(t, err)
	})

	t.Run("compile", func(t *testing.T) {
		_, err := Compile(&model.FilterRule{Mode: ModeMatch, Action: ActionRead, Pattern: pattern})
		assertInvalidPatternError(t, err)
	})
}

func TestPatternValidationErrorsUsePrefix(t *testing.T) {
	tests := []struct {
		name       string
		pattern    string
		wantDetail string
	}{
		{name: "empty", pattern: "", wantDetail: "pattern is required"},
		{name: "whitespace only", pattern: "  \t ", wantDetail: "pattern is required"},
		{name: "too long", pattern: strings.Repeat("a", MaxPatternBytes+1), wantDetail: "must be at most 512 bytes"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ValidatePattern(tt.pattern)
			if err == nil {
				t.Fatal("expected a validation error")
			}
			msg := err.Error()
			if !strings.HasPrefix(msg, "invalid pattern: ") {
				t.Fatalf("error = %q, want prefix %q", msg, "invalid pattern: ")
			}
			if !strings.Contains(msg, tt.wantDetail) {
				t.Fatalf("error = %q, want detail %q", msg, tt.wantDetail)
			}
		})
	}
}
