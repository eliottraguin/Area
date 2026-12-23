package github

import (
	"net/http"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/internal/engine"
)

func limited(res *ghapi.Response) bool {
	return res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusForbidden && (res.Header.Get("Retry-After") != "" || res.Header.Get("X-RateLimit-Remaining") == "0")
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
