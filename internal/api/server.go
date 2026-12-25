package api

import (
	"net"
	"net/http"

	"go.uber.org/fx"

	"github.com/aryanvijaywargia/crossrig/internal/coding"
	"github.com/aryanvijaywargia/crossrig/internal/coding/helper"
	"github.com/aryanvijaywargia/crossrig/internal/config"
)

// Server implements the ServerInterface for the Crossrig API.
type Server struct {
	// allowedHosts are the hosts, beyond loopback, that a request may name in its
	// Host or Origin header: the bind host plus CROSSRIG_ALLOWED_HOSTS.
	allowedHosts []string
	// authToken is CROSSRIG_AUTH_TOKEN: when set, every request but the health
	// probe must send it as a bearer token.
	authToken string
	// version is the build version that GET /api/health reports.
	version BuildVersion
	// coding has the sessions and what follows from them.
	coding *coding.Service
	// helpers let the user's own agent work for them. It is nil with CROSSRIG_AI_DISABLED, and on a
	// system where that does not work.
	helpers *codingHelpers
}

// BuildVersion is the version that the build sets in cmd/crossrig, which
// `crossrig version` prints.
type BuildVersion string

// Module provides the API handlers.
var Module = fx.Module("api",
	fx.Provide(newConfiguredServer),
	fx.Provide(NewRouter),
)

// NewServer creates a new API server on the sessions.
func NewServer(sessions *coding.Service) *Server {
	return &Server{coding: sessions}
}

func newConfiguredServer(lc fx.Lifecycle, cfg *config.Config, version BuildVersion, sessions *coding.Service) *Server {
	server := NewServer(sessions)
	server.allowedHosts = append([]string{cfg.Server.Host}, cfg.Server.AllowedHosts...)
	server.authToken = cfg.Server.AuthToken
	server.version = version
	if !cfg.AgentsOff && helper.IsSupported {
		server.useHelpers(cfg.KeysFile())
		lc.Append(fx.StopHook(server.helpers.repairs.Close))
	}
	return server
}

// HealthCheck handles GET and HEAD /api/health.
func (s *Server) HealthCheck(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}{"ok", string(s.version)})
}

// forwardingHeaders are the headers a proxy adds. chi's RealIP rewrites RemoteAddr from
// the last three, so RemoteAddr is the peer's own address only when none is present.
var forwardingHeaders = []string{"Forwarded", "True-Client-IP", "X-Real-IP", "X-Forwarded-For"}

// fromLoopback reports a request that a client on this machine sent straight to the
// server. A request with a forwarding header came through a proxy, so it is not one,
// whatever address the header holds.
func fromLoopback(r *http.Request) bool {
	for _, name := range forwardingHeaders {
		if r.Header.Values(name) != nil {
			return false
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return config.IsLoopbackHost(host)
}
