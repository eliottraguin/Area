package github

import (
	"context"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
)

const APIHost = "api.github.com"

// newClient binds a GitHub API client to one AREA owner's delegated grant.
func newClient(ctx context.Context, access oauthflow.Access, owner string) (*ghapi.Client, error) {
	client, err := oauthflow.NewHTTPClient(ctx, access, owner)
	if err != nil {
		return nil, err
	}
	return ghapi.NewClient(client), nil
}
