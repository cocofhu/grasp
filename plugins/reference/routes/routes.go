// Package routes owns the selected reference HTTP endpoints.
package routes

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/http/mount"
	referencecodes "github.com/cocofhu/grasp/plugins/reference/api/errcodes"
)

type Handlers interface {
	ResolveReferenceSearch(*gin.Context) (string, chatref.ReferenceSearcher, func(*gin.Context, error))
	MCPReferenceArtifact(*gin.Context, error, error)
}

func Mount(g mount.Groups, h Handlers) {
	session := search(h, false)
	g.API.GET("/conversations/references/search", search(h, true))
	g.Conversation.GET("/references/search", session)
	g.Embed.GET("/references/search", session)
	g.Public.GET("/mcp/sessions/:sessionId/references/:refId", func(c *gin.Context) {
		h.MCPReferenceArtifact(c,
			apperr.New(http.StatusNotFound, referencecodes.ReferenceArtifactNotFound, "artifact reference not found", nil),
			apperr.New(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "artifact reference service unavailable", nil))
	})
}

// Resolve the user before interpreting a session or repository selection.
func search(h Handlers, launch bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, reader, fail := h.ResolveReferenceSearch(c)
		if reader == nil {
			return
		}
		ctx := c.Request.Context()
		query := searchQuery(c.Request)
		var result chatref.SearchResult
		var err error
		if launch {
			var repos []string
			if raw := c.Query("repositories"); raw != "" {
				repos = strings.Split(raw, ",")
			}
			result, err = reader.SearchLaunchReferences(ctx, user, c.Query("agent"), repos, query)
		} else {
			result, err = reader.SearchReferences(ctx, c.Param("id"), user, query)
		}
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

func searchQuery(r *http.Request) chatref.ReferenceSearchQuery {
	values := r.URL.Query()
	page, _ := strconv.Atoi(values.Get("page"))
	q := chatref.ReferenceSearchQuery{Lane: chatref.SearchLane(values.Get("lane")), Query: values.Get("q"), State: values.Get("state"), Page: page}
	if kind := values.Get("kind"); kind != "" {
		q.Kinds = []string{kind}
	}
	return q
}
