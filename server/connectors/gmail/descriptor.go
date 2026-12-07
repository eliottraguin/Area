// Package gmail is the Gmail connector.
package gmail

import "github.com/eliottraguin/area/server/internal/catalog"

// Descriptor declares what the connector offers to workflows.
func Descriptor() catalog.Service {
	return catalog.Service{
		ID:          "gmail",
		Name:        "Gmail",
		Description: "Mails of a Gmail mailbox",
		Actions: []catalog.Capability{{
			ID:          "message.received",
			Description: "A mail was received",
			// The mailbox is the one of the connected account.
			Outputs: map[string]catalog.ValueType{
				"message_id": catalog.String,
				"from":       catalog.String,
				"subject":    catalog.String,
				"body":       catalog.String,
			},
		}},
	}
}
