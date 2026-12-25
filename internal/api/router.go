package api

import (
	"net/http"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"

	"github.com/aryanvijaywargia/crossrig/internal/api/middleware"
	"github.com/aryanvijaywargia/crossrig/internal/web"
)

// NewRouter creates the main HTTP router with all handlers mounted. With
// CROSSRIG_AUTH_TOKEN set, every API route but the health probe needs the
// bearer token; API routes live under /api/. The SPA is served at "/" for
// production builds, and its pages load without the token.
func NewRouter(server *Server) http.Handler {
	r := chi.NewRouter()

	// Global middleware
	r.Use(chimiddleware.RequestID)
	r.Use(chimiddleware.RealIP)
	r.Use(logRequests(os.Stdout))
	r.Use(chimiddleware.Recoverer)
	// The guard runs ahead of auth: a loopback bind needs no credential, so
	// the guard is what keeps cross-site and DNS rebinding pages out.
	r.Use(middleware.HostOriginGuard(server.allowedHosts))
	r.Use(middleware.BearerToken(server.authToken))

	// Health endpoint (NOT in OpenAPI - routed directly), open even with a token
	r.Get("/api/health", server.HealthCheck)
	r.Head("/api/health", server.HealthCheck)

	// Mount OpenAPI handlers
	HandlerWithOptions(server, ChiServerOptions{
		BaseRouter:       r,
		ErrorHandlerFunc: writeParamError,
	})

	// An API path that no route takes fails as an API error, never as the SPA page.
	r.Handle(apiFallback, http.HandlerFunc(writeNoAPIRoute))

	// SPA: serve embedded web UI at root for production
	// In development, Vite serves the UI directly
	r.Handle("/*", web.Handler())

	return r
}

// apiFallback takes every path under /api/ that no API route takes.
const apiFallback = "/api/*"

// writeNoAPIRoute answers a path under /api/ that no route takes with the
// JSON error: 405 with an Allow header when a route takes the path with another
// method, else 404.
func writeNoAPIRoute(w http.ResponseWriter, r *http.Request) {
	routes := chi.RouteContext(r.Context()).Routes
	var allowed []string
	for _, method := range []string{
		http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
	} {
		rctx := chi.NewRouteContext()
		if routes.Match(rctx, method, r.URL.Path) && rctx.RoutePattern() != apiFallback {
			allowed = append(allowed, method)
		}
	}
	route := r.Method + " " + r.URL.Path
	if len(allowed) == 0 {
		writeError(w, http.StatusNotFound, "not_found", "no API route answers "+route)
		return
	}
	for _, method := range allowed {
		w.Header().Add("Allow", method)
	}
	writeError(w, http.StatusMethodNotAllowed, "method_not_allowed",
		route+" is not allowed; the route takes "+strings.Join(allowed, ", "))
}
