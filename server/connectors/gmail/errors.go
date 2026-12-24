package gmail

import (
	"errors"
	"net/http"

	"google.golang.org/api/googleapi"

	"github.com/eliottraguin/area/server/internal/engine"
)

// Use only known reasons. Google error bodies can include addresses and mail.
func forbidden(response *googleapi.Error) *engine.NodeError {
	for _, item := range response.Errors {
		if failure := forbiddenReason(item.Reason); failure != nil {
			return failure
		}
	}
	// Some Google APIs return the reason only in google.rpc.ErrorInfo.
	for _, detail := range response.Details {
		info, _ := detail.(map[string]any)
		reason, _ := info["reason"].(string)
		if failure := forbiddenReason(reason); failure != nil {
			return failure
		}
	}
	return &engine.NodeError{Code: "gmail_forbidden", Message: "Gmail denied this operation", Permanent: true}
}

func forbiddenReason(reason string) *engine.NodeError {
	switch reason {
	case "insufficientPermissions", "ACCESS_TOKEN_SCOPE_INSUFFICIENT":
		return &engine.NodeError{Code: "reconnect_required", Message: "Reconnect Gmail and allow both reading and sending mail", Permanent: true}
	case "accessNotConfigured", "SERVICE_DISABLED":
		return &engine.NodeError{Code: "gmail_api_disabled", Message: "Enable the Gmail API in the Google Cloud project", Permanent: true}
	case "domainPolicy":
		return &engine.NodeError{Code: "gmail_domain_policy", Message: "Ask the Google Workspace administrator to allow Gmail access", Permanent: true}
	case "dailyLimitExceeded", "dailyLimitExceededUnreg":
		return &engine.NodeError{Code: "gmail_daily_limit", Message: "Gmail daily quota exhausted. Check the project quota before trying again.", Permanent: true}
	case "rateLimitExceeded", "userRateLimitExceeded", "RATE_LIMIT_EXCEEDED":
		return &engine.NodeError{Code: "rate_limited", Message: "Gmail rate limit reached"}
	default:
		return nil
	}
}

// Reads use the engine's bounded retry count. A provider-specified delay
// requires a durable retry budget, which starts only when sending.
func readFailure(err error, message string) error {
	var node *engine.NodeError
	if errors.As(err, &node) {
		return node
	}
	var response *googleapi.Error
	if !errors.As(err, &response) {
		return &engine.NodeError{Code: engine.CodeReactionFailed, Message: message}
	}
	switch response.Code {
	case http.StatusForbidden:
		return forbidden(response)
	case http.StatusNotFound:
		return &engine.NodeError{Code: "gmail_not_found", Message: "The requested Gmail resource was not found", Permanent: true}
	case http.StatusTooManyRequests:
		return &engine.NodeError{Code: "rate_limited", Message: "Gmail rate limit reached"}
	}
	return &engine.NodeError{Code: engine.CodeReactionFailed, Message: message,
		Permanent: response.Code >= 400 && response.Code < 500 && response.Code != http.StatusRequestTimeout}
}
