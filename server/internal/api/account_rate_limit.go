package api

import (
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

const (
	accountRequestLimit = 10
	accountRateWindow   = time.Minute
	maxAccountRateKeys  = 4096
)

type accountRateKey struct {
	route   string
	address netip.Addr
}

// A shared fixed window bounds both request counts and memory use per API process.
type accountRateLimit struct {
	mu     sync.Mutex
	reset  time.Time
	counts map[accountRateKey]int
}

func (l *accountRateLimit) retryAfter(key accountRateKey, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !now.Before(l.reset) {
		clear(l.counts)
		l.reset = now.Add(accountRateWindow)
	}
	count := l.counts[key]
	if count >= accountRequestLimit || (count == 0 && len(l.counts) >= maxAccountRateKeys) {
		return l.reset.Sub(now)
	}
	l.counts[key] = count + 1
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

func (s *Server) accountRateExceeded(w http.ResponseWriter, r *http.Request, route string) bool {
	if s.accounts == nil || r.Method != http.MethodPost || (route != "/accounts" && route != "/sessions") {
		return false
	}
	key := accountRateKey{route: route, address: s.accountClientAddress(r)}
	wait := s.accounts.rate.retryAfter(key, time.Now())
	if wait == 0 {
		return false
	}
	seconds := int((wait + time.Second - 1) / time.Second)
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	s.writeProblem(w, http.StatusTooManyRequests, http.StatusText(http.StatusTooManyRequests), "")
	return true
}
