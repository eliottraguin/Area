package api

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"
)

// No connector is registered yet, so both descriptions list no service.

// GetAbout describes the server in the format the project requires.
func (s *Server) GetAbout(ctx context.Context, _ GetAboutRequestObject) (GetAboutResponseObject, error) {
	host, _ := ctx.Value(clientHostKey{}).(string)
	return GetAbout200JSONResponse{
		Client: AboutClient{Host: host},
		Server: AboutServer{CurrentTime: time.Now().Unix(), Services: []AboutService{}},
	}, nil
}

// ListServices lists the services with their Actions and REActions.
func (s *Server) ListServices(context.Context, ListServicesRequestObject) (ListServicesResponseObject, error) {
	return ListServices200JSONResponse{Services: []Service{}}, nil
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
