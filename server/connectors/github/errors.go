package github

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/internal/engine"
)

// The SDK recognizes secondary limits from the error body even when the
// primary quota is still available and GitHub omits Retry-After.
func rateLimit(res *ghapi.Response, err error) *engine.NodeError {
	var primary *ghapi.RateLimitError
	var secondary *ghapi.AbuseRateLimitError
	var response *http.Response
	if res != nil {
		response = res.Response
	}
	switch {
	case errors.As(err, &primary):
		if response == nil {
			response = primary.Response
		}
	case errors.As(err, &secondary):
		if response == nil {
			response = secondary.Response
		}
	default:
		if !limited(response) {
			return nil
		}
	}
	var header http.Header
	if response != nil {
		header = response.Header
	}
	delay, invalid := retryDelay(header)
	if invalid != nil {
		return invalid
	}
	return &engine.NodeError{Code: "rate_limited", Message: "GitHub rate limit reached", RetryAfter: delay}
}

func limited(res *http.Response) bool {
	if res == nil {
		return false
	}
	return res.StatusCode == http.StatusTooManyRequests ||
		res.StatusCode == http.StatusForbidden &&
			(res.Header.Get("Retry-After") != "" || res.Header.Get("X-RateLimit-Remaining") == "0")
}

// Only an exhausted primary quota makes its reset time relevant.
func retryDelay(header http.Header) (time.Duration, *engine.NodeError) {
	delay := time.Minute
	if value := header.Get("Retry-After"); value != "" {
		if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 {
			// Saturate before converting provider seconds to nanoseconds.
			if seconds > int64(time.Duration(1<<63-1)/time.Second) {
				delay = time.Duration(1<<63 - 1)
			} else {
				delay = time.Duration(seconds) * time.Second
			}
		} else if date, err := http.ParseTime(value); err == nil {
			delay = time.Until(date)
		} else {
			return 0, &engine.NodeError{Code: "rate_limit_invalid", Message: "GitHub returned an invalid retry delay", Permanent: true}
		}
	} else if value := header.Get("X-RateLimit-Reset"); value != "" && header.Get("X-RateLimit-Remaining") == "0" {
		if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds > 0 {
			delay = time.Until(time.Unix(seconds, 0))
		} else {
			return 0, &engine.NodeError{Code: "rate_limit_invalid", Message: "GitHub returned an invalid retry delay", Permanent: true}
		}
	}
	if delay < time.Second {
		delay = time.Second
	}
	return delay, nil
}

// Keep provider payloads out of history. GitHub intentionally uses 404
// for both private resources and resources that do not exist.
func refusal(status int) *engine.NodeError {
	switch status {
	case http.StatusUnauthorized:
		return permanent("reconnect_required", "Reconnect GitHub")
	case http.StatusForbidden:
		return permanent("insufficient_permissions", "Check GitHub Issues permissions and organization access")
	case http.StatusNotFound:
		return permanent("repository_unavailable", "Check the GitHub repository, issue number and your access")
	case http.StatusGone:
		return permanent("issues_disabled", "Check whether Issues is enabled on this GitHub repository")
	case http.StatusUnprocessableEntity:
		return permanent(engine.CodeInvalidValue, "GitHub rejected the issue parameters")
	default:
		return permanent(engine.CodeReactionFailed, "GitHub rejected the request")
	}
}

func permanent(code, message string) *engine.NodeError {
	return &engine.NodeError{Code: code, Message: message, Permanent: true}
}
