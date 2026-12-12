package github

import (
	"context"
	"net/http"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
)

const APIHost = "api.github.com"

// newClient binds a GitHub API client to one AREA owner's delegated grant.
func newClient(ctx context.Context, access oauthflow.Access, owner string) (*ghapi.Client, error) {
	authorized, err := access.Authorize(ctx, owner)
	if err != nil {
		return nil, err
	}
	client := oauthflow.Client(ctx)
	client.Transport = authorizedTransport{authorized}
	return ghapi.NewClient(client), nil
}

type authorizedTransport struct{ client *oauthflow.Authorized }

func (t authorizedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.client.Do(req.Clone(req.Context()))
}
