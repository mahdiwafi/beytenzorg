package api

import (
	"net"
	"net/http"
	"strconv"
	"strings"
)

// R1.8/D60 — abuse controls on the unauthenticated endpoints. Register, login
// and the password-reset request are the only doors a stranger can knock on
// without a token, so they are the ones a bot hammers.

// limited wraps a public handler with the per-IP limit. The key is the action
// *plus* the IP, so an IP that burns its login attempts can still register —
// the limit bounds each door, not the caller's whole session.
func (s *Server) limited(action string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ok, retry := s.limiter.Allow(action + "|" + clientIP(r))
		if !ok {
			// Retry-After is whole seconds and never rounds down to zero: a
			// client told "0 seconds" would hammer immediately.
			secs := int(retry.Seconds()) + 1
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			// R1.10 — the form quotes the wait back to the reader instead of
			// pretending the credentials were wrong.
			writeErrorCode(w, http.StatusTooManyRequests, "too many attempts — try again in a moment", "too_many_attempts")
			return
		}
		next(w, r)
	}
}

// clientIP is the address the limit is counted against.
//
// The app runs behind the Next proxy, which forwards the client address in
// X-Forwarded-For; without that header every caller would look like the proxy
// itself and one busy minute would lock out the whole club. The *last* entry is
// used, not the first: a value the client made up sits at the front of the
// chain, while the entry the closest trusted hop appended sits at the end.
// A deployment that exposes the backend directly should not trust the header at
// all — that is the one thing the limit assumes about how this is reached.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if i := strings.LastIndexByte(xff, ','); i >= 0 {
			xff = xff[i+1:]
		}
		if ip := strings.TrimSpace(xff); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
