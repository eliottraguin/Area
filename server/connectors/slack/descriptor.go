// Package slack is the Slack connector.
package slack

import "github.com/eliottraguin/area/server/internal/catalog"

// Descriptor declares what the connector offers to workflows.
func Descriptor() catalog.Service {
	channel := catalog.Parameter{Name: "channel", Type: catalog.String, Required: true, AccountBound: true}
	return catalog.Service{
		ID:          "slack",
		Name:        "Slack",
		Description: "Messages in a Slack workspace",
		// TODO: Actions are not yet implemented. They will be used to trigger workflows when a message is posted in a channel.
		// Actions: []catalog.Capability{{
		// 	ID:          "message.posted",
		// 	Description: "A message was posted in a channel",
		// 	Parameters:  []catalog.Parameter{channel},
		// 	Outputs: map[string]catalog.ValueType{
		// 		"message_id": catalog.String,
		// 		"channel":    catalog.String,
		// 		"user":       catalog.String,
		// 		"text":       catalog.String,
		// 	},
		// }},
		Reactions: []catalog.Capability{{
			ID:          "message.post",
			Description: "Post a message",
			Parameters: []catalog.Parameter{
				channel,
				{Name: "message", Type: catalog.String, Required: true},
			},
			Outputs: map[string]catalog.ValueType{
				"message_id": catalog.String,
				"channel":    catalog.String,
			},
		}},
	}
}
