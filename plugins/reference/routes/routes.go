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
	transport "github.com/cocofhu/grasp/plugins/http/artifacts"
	"github.com/cocofhu/grasp/plugins/http/mount"
	referencecodes "github.com/cocofhu/grasp/plugins/reference/api/errcodes"
)

type Handlers interface {
	ResolveReferenceSearch(*gin.Context) (string, chatref.ReferenceSearcher, func(*gin.Context, error))
	ReferenceDownloadConfig() transport.ReferenceDownload
}

func Mount(g mount.Groups, h Handlers) {
	session := search(h, false)
	g.API.GET("/conversations/references/search", search(h, true))
	g.Conversation.GET("/references/search", session)
	g.Embed.GET("/references/search", session)
	if g.HasPart("artifact") {
		g.Public.GET("/mcp/sessions/:sessionId/references/:refId", download(h))
	}
}

// download streams only the revision attached to the destination session.
func download(h Handlers) gin.HandlerFunc {
	missing := apperr.New(http.StatusNotFound, referencecodes.ReferenceArtifactNotFound, "artifact reference not found", nil)
	unavailable := apperr.New(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "artifact reference service unavailable", nil)
	return func(c *gin.Context) {
		cfg := h.ReferenceDownloadConfig()
		if cfg.Resolver == nil || cfg.Files == nil {
			cfg.WriteError(c, unavailable)
			return
		}
		ctx := c.Request.Context()
		ref, err := cfg.Resolver.LookupAttached(ctx, c.Param("sessionId"), cfg.Bearer(c.GetHeader("Authorization")), c.Param("refId"))
		if transport.IsUnauthorized(err) {
			cfg.WriteError(c, cfg.Unauthorized)
			return
		}
		if errors.Is(err, recordsapi.ErrReferenceTargetNotFound) {
			cfg.WriteError(c, missing)
			return
		}
		if err != nil {
			cfg.WriteError(c, unavailable)
			return
		}
		rev, err := chatref.ArtifactRevision(i18n.EN, ref.Reference)
		if err != nil {
			cfg.WriteError(c, missing)
			return
		}
		file, err := cfg.Files.OpenFile(ctx, attachments.FileRef{ID: ref.Target, Revision: rev})
		if err != nil {
			cfg.WriteError(c, err)
			return
		}
		defer func() { _ = file.Reader.Close() }()
		transport.ServeOpenedArtifact(c, file, true)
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
