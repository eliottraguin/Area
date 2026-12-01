// Package api holds the HTTP layer generated from api/openapi.yaml and the
// handlers that implement it. Regenerate with `go generate ./...` after
// changing the contract; CI fails if the generated file is out of date.
package api

//go:generate go tool oapi-codegen -config oapi-codegen.yaml ../../../api/openapi.yaml
