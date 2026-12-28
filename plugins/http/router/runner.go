package router

import (
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/http/handlers"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

// Runner assembles only the platform RPC and the selected pinned file
// reader. No public mount, preview host, proxy, CORS or catch-all is shared.
func (inputs RouteInputs) Runner(h *handlers.Handlers) *gin.Engine {
	engine := gin.New()
	engine.RedirectTrailingSlash = false
	_ = engine.SetTrustedProxies(nil)
	// Recovery must never dump a request carrying a turn bearer.
	engine.Use(gin.RecoveryWithWriter(io.Discard))
	engine.POST(sessionMCP, runnerRequest, h.MCPRPC)
	if reader := inputs.runnerReference(h); reader != nil {
		engine.GET(sessionMCP+"/references/:refId", runnerRequest, reader)
	}
	return engine
}

func runnerRequest(c *gin.Context) {
	r := c.Request
	values := r.Header.Values("Authorization")
	if len(values) != 1 || !strings.HasPrefix(values[0], "Bearer ") || strings.TrimSpace(values[0][7:]) == "" {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	if r.URL.RawQuery != "" || r.URL.RawPath != "" || r.Header.Get("Mcp-Session-Id") != "" {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	// Binary registration is bounded by storage.max_file_bytes at the provider.
	if r.Header.Get("Content-Type") != "application/octet-stream" {
		r.Body = http.MaxBytesReader(c.Writer, r.Body, 64<<20)
	}
	c.Request = r.WithContext(mcp.RunnerContext(r.Context()))
}
