package gmail

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"

	"github.com/eliottraguin/area/server/internal/connections"
	"golang.org/x/oauth2"
)

// OAuthProvider reads the Gmail configuration and returns its consent flow.
// A nil provider means Gmail authorization has not been configured.
func OAuthProvider(getenv func(string) string) (connections.OAuthProvider, error) {
	clientID := getenv("AREA_GOOGLE_CLIENT_ID")
	if clientID == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(getenv("AREA_OAUTH_STATE_KEY"))
	if err != nil || len(key) != 32 {
		return nil, errors.New("AREA_OAUTH_STATE_KEY must be 32 bytes encoded in base64")
	}
	redirectURL, returnURL := getenv("AREA_GOOGLE_REDIRECT_URL"), getenv("AREA_OAUTH_RETURN_URL")
	if redirectURL == "" || returnURL == "" {
		return nil, errors.New("AREA_GOOGLE_REDIRECT_URL and AREA_OAUTH_RETURN_URL are required")
	}
	var stateKey [32]byte
	copy(stateKey[:], key)
	config := oauth2.Config{
		ClientID:    clientID,
		RedirectURL: redirectURL,
		Scopes:      []string{"https://www.googleapis.com/auth/gmail.readonly"},
		Endpoint: oauth2.Endpoint{
			AuthURL:  "https://accounts.google.com/o/oauth2/v2/auth",
			TokenURL: "https://oauth2.googleapis.com/token",
		},
	}
	return &oauthProvider{config: config, returnURL: returnURL, stateKey: stateKey}, nil
}

type oauthProvider struct {
	config    oauth2.Config
	returnURL string
	stateKey  [32]byte
}

func (p *oauthProvider) ReturnURL() string { return p.returnURL }

func (p *oauthProvider) AuthorizationURL(state string) string {
	mac := hmac.New(sha256.New, p.stateKey[:])
	_, _ = mac.Write([]byte("area:gmail:pkce:" + state))
	verifier := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return p.config.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.S256ChallengeOption(verifier))
}
