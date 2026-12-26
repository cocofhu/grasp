// Package routes owns the selected reference HTTP endpoints.
package routes

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	recordsapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/http/mount"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	referencecodes "github.com/cocofhu/grasp/plugins/reference/api/errcodes"
)

type Handlers interface {
	ResolveReferenceSearch(*gin.Context) (string, chatref.ReferenceSearcher, func(*gin.Context, error))
	BearerToken(*gin.Context) string
	APIErrorWriter() func(*gin.Context, error)
}

type Inputs struct {
	MCP       *mcp.Host
	Downloads interface {
		Download(*gin.Context, attachments.FileRef) error
	} `cap:"artifact.downloads" optional:"true"`
}

func Mount(g mount.Groups, h Handlers, in Inputs) {
	session := search(h, false)
	g.API.GET("/conversations/references/search", search(h, true))
	g.Conversation.GET("/references/search", session)
	g.Embed.GET("/references/search", session)
	if g.HasPart("artifact") {
		g.Public.GET("/mcp/sessions/:sessionId/references/:refId", download(h, in))
	}
}

// download streams only the revision attached to the destination session.
func download(h Handlers, in Inputs) gin.HandlerFunc {
	writeError := h.APIErrorWriter()
	unauthorized := apperr.New(http.StatusUnauthorized, apperr.AuthenticationRequired, "unauthorized", nil)
	missing := apperr.New(http.StatusNotFound, referencecodes.ReferenceArtifactNotFound, "artifact reference not found", nil)
	unavailable := apperr.New(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "artifact reference service unavailable", nil)
	return func(c *gin.Context) {
		if in.MCP == nil || in.Downloads == nil {
			writeError(c, unavailable)
			return
		}
		ctx := c.Request.Context()
		ref, err := in.MCP.LookupAttached(ctx, c.Param("sessionId"), h.BearerToken(c), c.Param("refId"))
		if errors.Is(err, mcp.ErrUnauthorized) {
			writeError(c, unauthorized)
			return
		}
		if errors.Is(err, recordsapi.ErrReferenceTargetNotFound) {
			writeError(c, missing)
			return
		}
		if err != nil {
			writeError(c, unavailable)
			return
		}
		rev, err := chatref.ArtifactRevision(i18n.EN, ref.Reference)
		if err != nil {
			writeError(c, missing)
			return
		}
		if err := in.Downloads.Download(c, attachments.FileRef{ID: ref.Target, Revision: rev}); err != nil {
			writeError(c, err)
		}
	}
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
