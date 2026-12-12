package slack

import "github.com/eliottraguin/area/server/connectors/internal/registration"

func Register() registration.Connector {
	return registration.Connector{Descriptor: Descriptor}
}
