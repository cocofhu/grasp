package previewrouting

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/gin-gonic/gin"

	shareapi "github.com/cocofhu/grasp/internal/share/api"
)

const (
	httpScheme  = "http"
	httpsScheme = "https"
)

func OriginOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != httpScheme && u.Scheme != httpsScheme) {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// SameOriginRequest requires the browser's Origin header and a matching host.
func SameOriginRequest(c *gin.Context) bool {
	u, err := url.Parse(strings.TrimSpace(c.GetHeader("Origin")))
	return err == nil && u.Host != "" && strings.EqualFold(u.Host, strings.TrimSpace(c.Request.Host))
}

// TicketInRealm checks the ticket's stored scope before it is consumed.
func TicketInRealm(ctx context.Context, embed shareapi.Embedding, ticket string) bool {
	claims, ok := embed.PeekTicket(ctx, ticket)
	return ok && claims.Kind == shareapi.EmbedSolo && claims.Username != ""
}

func TicketOrigin(c *gin.Context, embed shareapi.Embedding, runID, nodeID string) (gin.H, bool) {
	claims, ok := embed.PeekTicket(c.Request.Context(), c.Query("ticket"))
	if !ok || claims.Kind != shareapi.EmbedSolo || claims.Username == "" || claims.RunID != runID || (nodeID != "" && nodeID != claims.NodeID) {
		return nil, false
	}
	return gin.H{"origin": claims.GraspOrigin, "runId": claims.RunID, "nodeId": claims.NodeID, "kind": claims.Kind}, true
}

// ServeEmbedPage renders the drawer with its registered preview framing origin.
func ServeEmbedPage(c *gin.Context, origin string) {
	ancestors := "'none'"
	if origin != "" {
		ancestors = origin
		// The launcher substitutes the Grasp hostname when a preview port is
		// published on loopback and Grasp is reached from another machine.
		page, _ := url.Parse("http://" + c.Request.Host)
		u, _ := url.Parse(origin)
		if page != nil && page.Hostname() != "" && !loopbackPreviewHost(page.Hostname()) && loopbackPreviewHost(u.Hostname()) {
			host := page.Hostname()
			if port := u.Port(); port != "" {
				host = net.JoinHostPort(host, port)
			} else if strings.Contains(host, ":") {
				host = "[" + host + "]"
			}
			ancestors += " " + u.Scheme + "://" + host
		}
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "frame-ancestors "+ancestors)
	b, err := os.ReadFile("./web/dist/index.html")
	if err != nil {
		c.String(http.StatusOK, "<!doctype html><html><head><meta charset=\"utf-8\"><title>Grasp</title></head><body></body></html>")
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", b)
}

func loopbackPreviewHost(host string) bool {
	return strings.EqualFold(host, "localhost") || host == "127.0.0.1" || host == "::1"
}
