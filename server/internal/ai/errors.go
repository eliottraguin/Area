package ai

import "net/http"

// Failure says why a provider gave no answer. It never carries the response of
// the provider, which could quote the key or the text sent.
type Failure string

// The failures a caller tells apart.
const (
	KeyRejected Failure = "the provider refused the API key"
	RateLimited Failure = "the provider limits this account"
	BadRequest  Failure = "the provider rejected the request, check the model name"
	Unavailable Failure = "the provider could not be reached"
	Refused     Failure = "the model declined to answer"
	Truncated   Failure = "the answer is longer than allowed"
)

func (f Failure) Error() string { return string(f) }

// Permanent says that sending the same request again would fail the same way.
func (f Failure) Permanent() bool {
	return f != RateLimited && f != Unavailable
}

func statusFailure(status int) Failure {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return KeyRejected
	case status == http.StatusTooManyRequests:
		return RateLimited
	case status == http.StatusRequestTimeout || status == http.StatusConflict || status >= http.StatusInternalServerError:
		return Unavailable
	default:
		return BadRequest
	}
}
