package router

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/plugin"
)

// pluginRoutes mounts the routes registered by the selected plugins.
type pluginRoutes struct {
	routes  []plugin.Route
	mounted []bool
}

func newPluginRoutes(h *plugin.Host) *pluginRoutes {
	routes := h.Routes()
	return &pluginRoutes{routes: routes, mounted: make([]bool, len(routes))}
}

// claim registers the plugin handler for a core route on group, after the
// core handlers that authenticate the caller and resolve its scope. The route
// is not registered when no selected plugin claims it.
func (p *pluginRoutes) claim(group *gin.RouterGroup, method, path string, core ...gin.HandlerFunc) {
	full := strings.TrimSuffix(group.BasePath(), "/") + path
	for i, r := range p.routes {
		if !r.New() && r.Method == method && r.Path == full {
			p.mounted[i] = true
			group.Handle(method, path, append(core, servePlugin(r.Handler))...)
			return
		}
	}
}

// mountNew registers the routes under /api/plugins/ on the /api group.
func (p *pluginRoutes) mountNew(api *gin.RouterGroup) {
	for i, r := range p.routes {
		if r.New() {
			p.mounted[i] = true
			api.Handle(r.Method, strings.TrimPrefix(r.Path, api.BasePath()), servePlugin(r.Handler))
		}
	}
}

// requireMounted refuses a plugin route that the core does not register.
func (p *pluginRoutes) requireMounted() {
	for i, r := range p.routes {
		if !p.mounted[i] {
			panic(fmt.Sprintf("plugin %s handles %s %s, which is neither a core route it can claim nor under %s%s/",
				r.Plugin, r.Method, r.Path, plugin.PluginRoutePrefix, r.Plugin))
		}
	}
}

func servePlugin(handler http.Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		for _, param := range c.Params {
			c.Request.SetPathValue(param.Key, param.Value)
		}
		handler.ServeHTTP(c.Writer, c.Request)
	}
}
