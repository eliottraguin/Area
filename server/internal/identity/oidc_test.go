package identity

import (
	"strings"
	"testing"
)

func TestVerifiedAddress(t *testing.T) {
	for _, tc := range []struct {
		email          string
		verified, want bool
	}{
		{"person@example.test", true, true},
		{"person@example.test", false, false},
		{"Person <person@example.test>", true, false},
		{"", true, false},
	} {
		if verifiedAddress(VerifiedIdentity{Email: tc.email, EmailVerified: tc.verified}) != tc.want {
			t.Errorf("unexpected result for %q, verified=%t", tc.email, tc.verified)
		}
	}
}

func TestRejectInvalidOIDCStart(t *testing.T) {
	o := &OIDCFlow{OIDC: &OIDC{destinations: map[string]string{"web": "https://area.example/finish"}}}
	for _, tc := range []struct{ client, challenge string }{
		{"web", "invalid"},
		{"web", strings.Repeat("x", 43)},
		{"https://evil.example", strings.Repeat("A", 43)},
		{"native", strings.Repeat("A", 43)},
	} {
		if _, err := o.Start(t.Context(), tc.client, tc.challenge, ""); err == nil {
			t.Error("accepted invalid request")
		}
	}
}
