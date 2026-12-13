package slack

import (
	"context"
	"time"

	slackapi "github.com/slack-go/slack"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
)

const APIHost = "slack.com"

type clientAPI struct {
	*slackapi.Client
	transport *boundedTransport
}

// newClient binds Slack API calls to the workflow owner's delegated grant.
func newClient(ctx context.Context, access oauthflow.Access, owner string) (*clientAPI, error) {
	client, err := oauthflow.NewHTTPClient(ctx, access, owner)
	if err != nil {
		return nil, err
	}
	client.Timeout = 10 * time.Second
	transport := &boundedTransport{next: client.Transport}
	client.Transport = transport
	return &clientAPI{Client: slackapi.New("", slackapi.OptionHTTPClient(client)), transport: transport}, nil
}
