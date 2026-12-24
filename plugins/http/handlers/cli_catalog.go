package handlers

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

// ListCliBackendModels answers a tool's platform model choices. OpenCode official
// mode merges provider opencode and opencode-go from the shared catalog; other
// tools have a shipped shortlist, optionally for one vendor site (?site=).
// Unknown backends yield an empty list.
func (h *Handlers) ListCliBackendModels(c *gin.Context) {
	models, err := h.cliSiteModels(c.Request.Context(), c.Param("backend"), c.Query("site"))
	if err != nil {
		writeError(c, apperr.Wrap(err, http.StatusBadGateway, agentcodes.ModelCatalogUnavailable, "The model list is unavailable", nil))
		return
	}
	c.JSON(http.StatusOK, gin.H{"models": models})
}

// cliSiteModels answers a site's own list when the tool ships one, and the
// tool's regular list otherwise.
func (h *Handlers) cliSiteModels(ctx context.Context, backend, site string) ([]clicatalog.Model, error) {
	if models, ok := clicatalog.SiteModels(backend, site); ok {
		return models, nil
	}
	return h.cliBackendModels(ctx, backend)
}

func (h *Handlers) cliBackendModels(ctx context.Context, backend string) ([]clicatalog.Model, error) {
	if strings.ToLower(strings.TrimSpace(backend)) == string(clicatalog.BackendOpenCode) && h.OpenCodeCatalog != nil {
		out := make([]clicatalog.Model, 0)
		for _, providerID := range []string{"opencode", "opencode-go"} {
			models, err := h.OpenCodeCatalog.Models(ctx, providerID)
			if err != nil {
				return nil, err
			}
			for _, model := range models {
				id := strings.TrimSpace(model.ID)
				if id == "" || strings.Contains(id, "/") {
					continue
				}
				out = append(out, clicatalog.Model{ID: providerID + "/" + id, Name: model.Name, Vendor: providerID})
			}
		}
		return out, nil
	}
	return clicatalog.Models(backend), nil
}
