package pullpolicy

import (
	"math"
	"strconv"
	"strings"
)

const backoffBase = 1.8

func ComputeNextCheckAt(
	now int64,
	intervalSeconds int64,
	maxBackoffSeconds int64,
	consecutiveFailures int64,
	retryAfterUntil int64,
	cacheControl string,
	expiresAt int64,
) int64 {
	if intervalSeconds <= 0 {
		intervalSeconds = 1
	}
	if maxBackoffSeconds <= 0 {
		maxBackoffSeconds = intervalSeconds
	}

	branchDelay := intervalSeconds

	if retryAfterDelay := retryAfterUntil - now; retryAfterDelay > branchDelay {
		branchDelay = retryAfterDelay
	}

	if cacheMaxAge := parseCacheControlMaxAgeSeconds(cacheControl); cacheMaxAge > 0 {
		if cacheMaxAge > branchDelay {
			branchDelay = cacheMaxAge
		}
	}

	if expiresDelay := expiresAt - now; expiresDelay > branchDelay {
		branchDelay = expiresDelay
	}

	if consecutiveFailures > 0 {
		backoffSeconds := calculateBackoffSeconds(intervalSeconds, consecutiveFailures, maxBackoffSeconds)
		if backoffSeconds > branchDelay {
			branchDelay = backoffSeconds
		}
	}

	if branchDelay < 0 {
		branchDelay = 0
	}

	if branchDelay > maxBackoffSeconds {
		branchDelay = maxBackoffSeconds
	}

	return now + branchDelay
}

func calculateBackoffSeconds(intervalSeconds, failures, maxBackoffSeconds int64) int64 {
	if failures <= 0 {
		return 0
	}

	backoff := float64(intervalSeconds) * math.Pow(backoffBase, float64(failures))
	// Compare in float64 before converting: casting an out-of-range float64 to
	// int64 is implementation-defined and wraps to a negative value on amd64.
	if backoff >= float64(maxBackoffSeconds) {
		return maxBackoffSeconds
	}

	return int64(backoff)
}

func parseCacheControlMaxAgeSeconds(cacheControl string) int64 {
	if strings.TrimSpace(cacheControl) == "" {
		return 0
	}

	for part := range strings.SplitSeq(cacheControl, ",") {
		token := strings.TrimSpace(strings.ToLower(part))
		if !strings.HasPrefix(token, "max-age=") {
			continue
		}

		raw := strings.TrimSpace(strings.TrimPrefix(token, "max-age="))
		seconds, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || seconds <= 0 {
			return 0
		}

		return seconds
	}

	return 0
}
