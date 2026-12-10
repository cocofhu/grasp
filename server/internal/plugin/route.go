package plugin

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// PluginRoutePrefix is where routes that are new to the core live:
// /api/plugins/<name>/ for the plugin called name.
const PluginRoutePrefix = "/api/plugins/"

// Route is an HTTP endpoint served by a plugin. Path uses the router's
// syntax, ":name" for a parameter and "*name" for a trailing wildcard; the
// handler reads parameters with Request.PathValue.
type Route struct {
	Plugin  string
	Method  string
	Path    string
	Handler http.Handler
}

// Handle serves method and path with handler. A plugin either claims a route
// that the core registers for a module the plugin implements, which keeps
// that route's path, middleware and registration order, or adds a route
// under /api/plugins/<name>/. The router refuses to start when a plugin
// registers any other path.
func (h *Host) Handle(method, path string, handler http.Handler) error {
	if h.current == "" {
		return fmt.Errorf("route %s %s must be registered by a plugin", method, path)
	}
	if method == "" || method != strings.ToUpper(method) || !strings.HasPrefix(path, "/") || handler == nil {
		return fmt.Errorf("plugin %s: invalid route %q %q", h.current, method, path)
	}
	if rest, ok := strings.CutPrefix(path, PluginRoutePrefix); ok && !strings.HasPrefix(rest, h.current+"/") {
		return fmt.Errorf("plugin %s: route %s must be under %s%s/", h.current, path, PluginRoutePrefix, h.current)
	}
	for _, r := range h.routes {
		if r.Method == method && r.Path == path {
			return fmt.Errorf("route %s %s is already handled by plugin %s", method, path, r.Plugin)
		}
	}
	h.routes = append(h.routes, Route{Plugin: h.current, Method: method, Path: path, Handler: handler})
	return nil
}

// Routes returns the plugin routes in registration order. A nil host has none.
func (h *Host) Routes() []Route {
	if h == nil {
		return nil
	}
	return append([]Route(nil), h.routes...)
}

// New reports whether the route lives under the plugin's own prefix rather
// than claiming a core route.
func (r Route) New() bool {
	return strings.HasPrefix(r.Path, PluginRoutePrefix+r.Plugin+"/")
}

// Claim is what the core resolved for a request to a claimed route before the
// plugin handler runs: a value defined by the route's owner, such as the
// caller scope of a reference route, and how to report a failure in the
// route's error format.
type Claim[T any] struct {
	Value T
	Fail  func(error)
}

type claimKey[T any] struct{}

// WithClaim returns ctx carrying claim for the plugin handler.
func WithClaim[T any](ctx context.Context, claim Claim[T]) context.Context {
	return context.WithValue(ctx, claimKey[T]{}, claim)
}

// ClaimFrom returns the claim the core attached to ctx. It reports false when
// the core resolved nothing of type T.
func ClaimFrom[T any](ctx context.Context) (Claim[T], bool) {
	claim, ok := ctx.Value(claimKey[T]{}).(Claim[T])
	return claim, ok && claim.Fail != nil
}
