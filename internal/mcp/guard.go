package mcp

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
)

// hostGuard rejects anything that looks like a browser reaching this listener
// and restricts the Host header to loopback, an explicit non-wildcard bind
// address, or operator-whitelisted hosts (--allowed-host).
//
// It is stricter than internal/api's originGuard, deliberately: that one protects
// a surface a browser is supposed to use, whereas nothing legitimate reaches this
// one from a page. The threat is DNS rebinding — a page the operator visits
// resolving a name to a local address and driving the MCP server. Three checks
// close it:
//
//   - the Host header must be a loopback name, the non-wildcard bind address, or
//     an explicit --allowed-host entry (e.g. a Docker service name), so a rebound
//     hostname does not match
//   - any Origin header at all is a rejection; a real MCP client is not a browser
//     and sends none, so its presence is itself the signal
//   - a Sec-Fetch-Site other than "none" means a browser initiated the request
//
// This runs before authentication, so a rebinding attempt never reaches the token
// lookup and cannot be used to probe for one.
func hostGuard(bindAddr string, allowedHosts []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isAllowedHost(r.Host, bindAddr, allowedHosts) {
			writeGuardError(w, "forbidden: unexpected Host header")
			return
		}
		if r.Header.Get("Origin") != "" {
			writeGuardError(w, "forbidden: browser-originated requests are not accepted here")
			return
		}
		if s := r.Header.Get("Sec-Fetch-Site"); s != "" && s != "none" {
			writeGuardError(w, "forbidden: browser-originated requests are not accepted here")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func loopbackGuard(next http.Handler) http.Handler {
	return hostGuard("", nil, next)
}

func isAllowedHost(hostport, bindAddr string, allowedHosts []string) bool {
	if isLoopbackHost(hostport) {
		return true
	}
	h := reqHostname(hostport)
	if h == "" {
		return false
	}
	if bindHost := reqHostname(bindAddr); bindHost != "" && bindHost != "0.0.0.0" && bindHost != "::" {
		if strings.EqualFold(h, bindHost) {
			return true
		}
	}
	for _, allowed := range allowedHosts {
		if ah := reqHostname(allowed); ah != "" && strings.EqualFold(h, ah) {
			return true
		}
	}
	return false
}

func isLoopbackHost(hostport string) bool {
	h := reqHostname(hostport)
	switch strings.ToLower(h) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	// Any other loopback literal (127.0.0.2, say) is still local.
	if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

func reqHostname(hostport string) string {
	hostport = strings.TrimSpace(hostport)
	if hostport == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(hostport, "[]")
}

func writeGuardError(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	json.NewEncoder(w).Encode(map[string]string{"error": msg}) //nolint:errcheck
}
