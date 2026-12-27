package slack

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/connectors/internal/registration"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/hooks"
)

func Register() registration.Connector {
	return registration.Connector{
		Descriptor: Descriptor,
		OAuth:      OAuthProvider,
		Workflow: func(pool *pgxpool.Pool, key [32]byte, provider connections.OAuthProvider) registration.Workflow {
			if provider == nil {
				return registration.Workflow{}
			}
			refresher, _ := provider.(connections.TokenRefresher)
			access := oauthflow.Access{Pool: pool, Key: key, Service: Descriptor().ID, Host: APIHost, Refresher: refresher}
			return registration.Workflow{
				Reaction: Reactions{Access: access},
				Pollers:  map[string]hooks.Poller{messagePosted: channelSource{access}.poll},
			}
		},
	}
}
