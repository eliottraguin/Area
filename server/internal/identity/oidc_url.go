package identity

import (
	"net/url"
	"strings"
)

// ValidOIDCURL checks that an OIDC redirect is HTTPS or local HTTP and contains no credentials, query, or fragment.
func ValidOIDCURL(raw, requiredPath string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#\\") {
		return false
	}
	if requiredPath != "" && u.EscapedPath() != requiredPath {
		return false
	}
	local := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	return u.Scheme == "https" || (u.Scheme == "http" && local)
}
