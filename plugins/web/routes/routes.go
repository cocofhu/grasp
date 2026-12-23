// Package routes serves the Web shell and its static files.
package routes

import (
	"net/http"
	"os"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/http/mount"
)

type Handlers interface{ WorkspaceFrameAncestors() []string }

func Mount(g mount.Groups, h Handlers) {
	r := g.Public
	// Vite-built SPA assets and self-hosted fonts, baked into the image at
	// ./web/dist (see deploy/grasp/Dockerfile). Served from the filesystem, not
	// embedded. /fonts must be mounted (and excluded from SPA NoRoute below)
	// so woff2 is not swallowed as index.html (OTS / Failed to decode).
	r.Static("/assets", "./web/dist/assets")
	r.Static("/fonts", "./web/dist/fonts")
	r.StaticFile("/favicon.ico", "./web/dist/favicon.ico")
	serveWorkspaceSPA := workspaceSPA(h.WorkspaceFrameAncestors())
	r.GET("/", serveWorkspaceSPA)
	r.HEAD("/", serveWorkspaceSPA)

	// SPA fallback: serve index.html for unknown non-API paths so vue-router
	// deep links work; real API/asset/mcp misses still 404.
	r.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path
		if p == "/preview-pick.js" ||
			strings.HasPrefix(p, "/assets/") ||
			strings.HasPrefix(p, "/fonts/") ||
			strings.HasPrefix(p, "/api/") ||
			strings.HasPrefix(p, "/mcp/") ||
			strings.HasPrefix(p, "/sandbox/") ||
			strings.HasPrefix(p, "/sandbox-bridge/") ||
			strings.HasPrefix(p, "/sandbox-vnc/") ||
			strings.HasPrefix(p, "/sandbox-audio/") ||
			strings.HasPrefix(p, "/preview/") ||
			strings.HasPrefix(p, "/preview-vnc/") ||
			strings.HasPrefix(p, "/embed/") ||
			strings.HasPrefix(p, "/embed-api/") ||
			strings.HasPrefix(p, "/public/") {
			// /mcp/ covers every platform MCP host
			c.String(http.StatusNotFound, "not found: %s", p)
			return
		}
		serveWorkspaceSPA(c)
	})

}

// workspaceFramingMeta tells the SPA that a framed workspace page is allowed;
// without it, a framed document renders only preview routes.
const workspaceFramingMeta = `<meta name="grasp-workspace-framing" content="allowed">`

var reWorkspaceHeadOpen = regexp.MustCompile(`(?i)<head[^>]*>`)

func workspaceSPA(frameAncestors []string) gin.HandlerFunc {
	if len(frameAncestors) == 0 {
		return func(c *gin.Context) {
			c.Header("X-Frame-Options", "DENY")
			c.Header("Content-Security-Policy", "frame-ancestors 'none'")
			c.File("./web/dist/index.html")
		}
	}
	policy := "frame-ancestors " + strings.Join(frameAncestors, " ")
	return func(c *gin.Context) {
		c.Header("Content-Security-Policy", policy)
		page, err := os.ReadFile("./web/dist/index.html")
		if err != nil {
			c.File("./web/dist/index.html")
			return
		}
		html := string(page)
		if loc := reWorkspaceHeadOpen.FindStringIndex(html); loc != nil {
			html = html[:loc[1]] + workspaceFramingMeta + html[loc[1]:]
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(html))
	}
}
