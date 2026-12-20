// Package github is the GitHub connector.
package github

import "github.com/eliottraguin/area/server/internal/catalog"

// Descriptor declares what the connector offers to workflows.
func Descriptor() catalog.Service {
	repository := catalog.Parameter{
		Name: "repository", Type: catalog.String, Required: true,
		Description: "Repository, as owner/name", AccountBound: true,
	}
	issue := map[string]catalog.ValueType{
		"number": catalog.Integer,
		"title":  catalog.String,
		"url":    catalog.String,
	}
	return catalog.Service{
		ID:          "github",
		Name:        "GitHub",
		Description: "Issues of a GitHub repository",
		Actions: []catalog.Capability{{
			ID:          "issue.opened",
			Description: "An issue was opened",
			Parameters:  []catalog.Parameter{repository},
			Outputs: map[string]catalog.ValueType{
				"repository": catalog.String,
				"number":     catalog.Integer,
				"title":      catalog.String,
				"body":       catalog.String,
				"url":        catalog.String,
			},
		}},
		Reactions: []catalog.Capability{
			{
				ID:          "issue.create",
				Description: "Create an issue",
				Parameters: []catalog.Parameter{
					repository,
					{Name: "title", Type: catalog.String, Required: true},
					{Name: "body", Type: catalog.String},
				},
				Outputs: issue,
			},
			{
				ID:          "issue.comment",
				Description: "Comment on an issue",
				Parameters: []catalog.Parameter{
					repository,
					{Name: "number", Type: catalog.Integer, Required: true, Description: "Issue number"},
					{Name: "body", Type: catalog.String, Required: true},
				},
				Outputs: map[string]catalog.ValueType{"url": catalog.String},
			},
		},
	}
}
