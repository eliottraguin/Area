package gmail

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
			refresher, _ := provider.(connections.TokenRefresher)
			access := oauthflow.Access{Pool: pool, Key: key, Service: Descriptor().ID, Host: APIHost, Refresher: refresher}
			workflow := registration.Workflow{Trigger: checkMailboxAccess(access)}
			if provider != nil {
				workflow.Reaction = Reactions{Access: access}
				workflow.Pollers = map[string]hooks.Poller{"message.received": mailbox{access}.poll}
			}
			return workflow
		},
	}
}
