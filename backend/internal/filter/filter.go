// Package filter compiles title-based filter rules and evaluates them against
// article titles. Pull, rule preview and apply-to-existing all run through
// this package so a pattern can never mean one thing on refresh and another in
// the preview.
package filter

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/0x2E/fusion/internal/model"
)

const (
	ModeMatch    = "match"
	ModeNotMatch = "not_match"

	ActionRead     = "read"
	ActionBookmark = "bookmark"
	ActionDrop     = "drop"

	// MaxPatternBytes bounds a stored pattern. It leaves plenty of room for a
	// real regex while keeping a pathological one cheap to compile and preview.
	MaxPatternBytes = 512
)

// Rule is a validated, compiled filter rule.
type Rule struct {
	FeedID  *int64
	GroupID *int64
	Mode    string
	Action  string

	pattern *regexp.Regexp
}

// ValidatePattern trims and validates a pattern, returning the form to store.
// Leading and trailing whitespace is almost always accidental and would make
// the stored pattern differ from what the preview showed.
func ValidatePattern(raw string) (string, error) {
	pattern, err := normalizePattern(raw)
	if err != nil {
		return "", err
	}
	if _, err := compilePattern(pattern); err != nil {
		return "", err
	}
	return pattern, nil
}

func normalizePattern(raw string) (string, error) {
	pattern := strings.TrimSpace(raw)
	if pattern == "" {
		return "", fmt.Errorf("invalid pattern: pattern is required")
	}
	if len(pattern) > MaxPatternBytes {
		return "", fmt.Errorf("invalid pattern: must be at most %d bytes", MaxPatternBytes)
	}
	return pattern, nil
}

// ValidateMode rejects modes outside the closed set.
func ValidateMode(mode string) error {
	if mode != ModeMatch && mode != ModeNotMatch {
		return fmt.Errorf("invalid mode")
	}
	return nil
}

// ValidateAction rejects actions outside the closed set.
func ValidateAction(action string) error {
	if action != ActionRead && action != ActionBookmark && action != ActionDrop {
		return fmt.Errorf("invalid action")
	}
	return nil
}

// compilePattern applies the case-insensitive default. A pattern may still
// opt out with an inline (?-i) flag.
func compilePattern(pattern string) (*regexp.Regexp, error) {
	re, err := regexp.Compile("(?i)" + pattern)
	if err == nil {
		return re, nil
	}
	// The (?i) prefix is internal; compile the user's own text so the error
	// detail refers to what they typed rather than to an invisible prefix.
	if _, rawErr := regexp.Compile(pattern); rawErr != nil {
		return nil, fmt.Errorf("invalid pattern: %w", rawErr)
	}
	// The prefixed form failed even though the user's pattern compiles. A
	// self-contained flag group should never cause that, but never leak the
	// internal prefix if a future regexp change makes it possible.
	return nil, fmt.Errorf("invalid pattern: pattern does not compile case-insensitively")
}

// Compile validates and compiles a stored rule. The pattern is compiled once.
func Compile(rule *model.FilterRule) (*Rule, error) {
	if err := ValidateMode(rule.Mode); err != nil {
		return nil, err
	}
	if err := ValidateAction(rule.Action); err != nil {
		return nil, err
	}
	pattern, err := normalizePattern(rule.Pattern)
	if err != nil {
		return nil, err
	}
	re, err := compilePattern(pattern)
	if err != nil {
		return nil, err
	}
	return &Rule{
		FeedID:  rule.FeedID,
		GroupID: rule.GroupID,
		Mode:    rule.Mode,
		Action:  rule.Action,
		pattern: re,
	}, nil
}

// CompileAll compiles a rule set. The first invalid rule fails the whole set,
// so callers can fall back to storing unfiltered items rather than half-apply
// a set of rules.
func CompileAll(rules []*model.FilterRule) ([]Rule, error) {
	compiled := make([]Rule, 0, len(rules))
	for _, rule := range rules {
		c, err := Compile(rule)
		if err != nil {
			return nil, fmt.Errorf("rule %d: %w", rule.ID, err)
		}
		compiled = append(compiled, *c)
	}
	return compiled, nil
}

// Resolve returns the rules whose scope covers the feed. Group scope is
// resolved at check time, so a feed that moves to another group follows the
// new group's rules on the next pull.
func Resolve(rules []Rule, feedID, groupID int64) []Rule {
	scoped := make([]Rule, 0, len(rules))
	for _, rule := range rules {
		switch {
		case rule.FeedID == nil && rule.GroupID == nil:
			scoped = append(scoped, rule)
		case rule.FeedID != nil && *rule.FeedID == feedID:
			scoped = append(scoped, rule)
		case rule.GroupID != nil && *rule.GroupID == groupID:
			scoped = append(scoped, rule)
		}
	}
	return scoped
}

// Hits reports whether the rule applies to a title. "not_match" inverts the
// regex result, so it acts on every article in scope the pattern does not
// catch.
func Hits(rule Rule, title string) bool {
	matched := rule.pattern.MatchString(title)
	if rule.Mode == ModeNotMatch {
		return !matched
	}
	return matched
}

// Outcome is the combined effect of every rule that hit one article.
type Outcome struct {
	Read     bool
	Bookmark bool
	Drop     bool
}

// Evaluate combines all rules that hit a title. Bookmark beats drop so an
// explicit "keep this" is never swallowed by a broader drop rule; a dropped
// article cannot also be marked read because it is never stored.
func Evaluate(rules []Rule, title string) Outcome {
	var outcome Outcome
	for _, rule := range rules {
		if !Hits(rule, title) {
			continue
		}
		switch rule.Action {
		case ActionRead:
			outcome.Read = true
		case ActionBookmark:
			outcome.Bookmark = true
		case ActionDrop:
			outcome.Drop = true
		}
	}
	if outcome.Bookmark {
		outcome.Drop = false
	}
	return outcome
}
