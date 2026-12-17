package api

import (
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/httprate"
)

const (
	accountRequestLimit = 10
	maxAccountRateKeys  = 4096
	accountRateWindow   = time.Minute
)

// accountRateKeys caps the number of new counters the library may allocate
// in a window. A full table still accepts requests from already known keys.
type accountRateKeys struct {
	mu    sync.Mutex
	reset time.Time
	keys  map[string]struct{}
	max   int
}

func (l *accountRateKeys) retryAfter(key string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !now.Before(l.reset) {
		clear(l.keys)
		l.reset = now.Add(accountRateWindow)
	}
	if _, exists := l.keys[key]; exists {
		return 0
	}
	if len(l.keys) >= l.max {
		return l.reset.Sub(now)
	}
	l.keys[key] = struct{}{}
	return 0
}

// WithTrustedProxyHeaders enables the address set by Caddy. The API listener
// must only be reachable by trusted services when this option is enabled.
func (s *Server) WithTrustedProxyHeaders(trust bool) *Server {
	s.trustProxyHeaders = trust
	return s
}

func (s *Server) accountClientAddress(r *http.Request) netip.Addr {
	if s.trustProxyHeaders {
		if addr, err := netip.ParseAddr(r.Header.Get("X-Area-Client-IP")); err == nil {
			return addr.Unmap()
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, _ := netip.ParseAddr(host)
	return addr.Unmap()
}

func (s *Server) newAccountRateLimiter() *httprate.RateLimiter {
	return httprate.NewRateLimiter(accountRequestLimit, accountRateWindow,
		httprate.WithLimitHandler(func(w http.ResponseWriter, _ *http.Request) {
			retryAfter := int((2 * accountRateWindow).Seconds())
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			s.writeProblem(w, http.StatusTooManyRequests,
				http.StatusText(http.StatusTooManyRequests), "")
		}),
	)
}

func (s *Server) accountRateExceeded(w http.ResponseWriter, r *http.Request, route string) bool {
	if s.accounts == nil || r.Method != http.MethodPost {
		return false
	}
	switch route {
	case "/accounts", "/accounts/confirm", "/sessions",
		"/oidc/{provider}/start", "/oidc/exchange", "/oidc/register",
		"/account/identities/{provider}/start", "/account/identities":
		address := httprate.CanonicalizeIP(s.accountClientAddress(r).WithZone("").String())
		key := route + " " + address
		if wait := s.accounts.rateKeys.retryAfter(key, time.Now()); wait > 0 {
			seconds := int((wait + time.Second - 1) / time.Second)
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			s.writeProblem(w, http.StatusTooManyRequests, http.StatusText(http.StatusTooManyRequests), "")
			return true
		}
		return s.accounts.rate.RespondOnLimit(w, r, key)
	default:
		return false
	}
}
