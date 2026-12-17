// Package gmail is the Gmail connector.
package gmail

import "github.com/eliottraguin/area/server/internal/catalog"

// Descriptor declares what the connector offers to workflows.
func Descriptor() catalog.Service {
	body := catalog.Parameter{Name: "body", Type: catalog.String, Required: true}
	return catalog.Service{
		ID:          "gmail",
		Name:        "Gmail",
		Description: "Mails of a Gmail mailbox",
		Actions: []catalog.Capability{{
			ID:          "message.received",
			Description: "A mail was received",
			Outputs: map[string]catalog.ValueType{
				"message_id": catalog.String,
				"from":       catalog.String,
				"subject":    catalog.String,
				"body":       catalog.String,
			},
		}},
		Reactions: []catalog.Capability{
			{
				ID:          "mail.send",
				Description: "Send a plain-text email",
				Parameters: []catalog.Parameter{
					{Name: "to", Type: catalog.String, Required: true},
					{Name: "subject", Type: catalog.String, Required: true},
					body,
				},
				Outputs: map[string]catalog.ValueType{"message_id": catalog.String},
			},
		},
	}
}
