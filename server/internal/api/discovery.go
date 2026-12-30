package api

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/eliottraguin/area/server/internal/catalog"
)

// catalogueVersion is the version of the GET /services format. Raise it only
// for a change that older clients cannot read.
const catalogueVersion = 1

// GetAbout describes the server in the format the project requires.
func (s *Server) GetAbout(ctx context.Context, _ GetAboutRequestObject) (GetAboutResponseObject, error) {
	host, _ := ctx.Value(clientHostKey{}).(string)
	services := make([]AboutService, 0, len(s.catalogue))
	for _, service := range s.catalogue {
		services = append(services, AboutService{
			Name:      service.ID,
			Actions:   aboutCapabilities(service.Actions),
			Reactions: aboutCapabilities(service.Reactions),
		})
	}
	return GetAbout200JSONResponse{
		Client: AboutClient{Host: host},
		Server: AboutServer{CurrentTime: time.Now().Unix(), Services: services},
	}, nil
}

// ListServices lists the services with their Actions and REActions.
func (s *Server) ListServices(context.Context, ListServicesRequestObject) (ListServicesResponseObject, error) {
	services := make([]Service, 0, len(s.catalogue))
	for _, service := range s.catalogue {
		var connection *ServiceConnection
		if service.Connection != "" {
			value := ServiceConnection(service.Connection)
			connection = &value
		}
		services = append(services, Service{
			Connection:  connection,
			Id:          service.ID,
			Name:        service.Name,
			Description: service.Description,
			Actions:     capabilities(service.Actions),
			Reactions:   capabilities(service.Reactions),
		})
	}
	return ListServices200JSONResponse{Version: catalogueVersion, Services: services}, nil
}

// The contract wants empty lists and objects, never null.

func aboutCapabilities(declared []catalog.Capability) []AboutCapability {
	out := make([]AboutCapability, 0, len(declared))
	for _, c := range declared {
		out = append(out, AboutCapability{Name: c.ID, Description: c.Description})
	}
	return out
}

func capabilities(declared []catalog.Capability) []Capability {
	out := make([]Capability, 0, len(declared))
	for _, c := range declared {
		parameters := make([]Parameter, 0, len(c.Parameters))
		for _, p := range c.Parameters {
			parameter := Parameter{Name: p.Name, Type: ValueType(p.Type), Required: p.Required}
			if p.Description != "" {
				parameter.Description = &p.Description
			}
			parameters = append(parameters, parameter)
		}
		outputs := make(map[string]ValueType, len(c.Outputs))
		for key, valueType := range c.Outputs {
			outputs[key] = ValueType(valueType)
		}
		out = append(out, Capability{Id: c.ID, Description: c.Description, Parameters: parameters, Outputs: outputs})
	}
	return out
}

type clientHostKey struct{}

// withClientHost records the caller's address for the handlers, which do not
// receive the request.
func withClientHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), clientHostKey{}, clientHost(r))))
	})
}

// clientHost returns the caller's IP address. Behind Caddy it is the last
// X-Forwarded-For entry. A direct caller can forge that header, so the value
// is only fit to be echoed back, never to take a decision.
func clientHost(r *http.Request) string {
	if forwarded := r.Header.Values("X-Forwarded-For"); len(forwarded) > 0 {
		entries := strings.Split(forwarded[len(forwarded)-1], ",")
		if ip := net.ParseIP(strings.TrimSpace(entries[len(entries)-1])); ip != nil {
			return ip.String()
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
