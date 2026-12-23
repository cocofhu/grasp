package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
)

func (h *Handlers) repositoryUser(c *gin.Context) (string, bool) {
	if h.Repositories == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "repository catalog unavailable", nil))
		return "", false
	}
	return h.sessionUser(c)
}

// ListRepositories handles GET /api/repositories.
func (h *Handlers) ListRepositories(c *gin.Context) {
	if _, ok := h.repositoryUser(c); !ok {
		return
	}
	rows, err := h.Repositories.List()
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, rows)
}

// GetRepository handles GET /api/repositories/:id.
func (h *Handlers) GetRepository(c *gin.Context) {
	if _, ok := h.repositoryUser(c); !ok {
		return
	}
	p, err := h.Repositories.Get(c.Param("id"))
	if err != nil {
		writeError(c, err)
		return
	}
	if h.Conversation == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, conversationcodes.ConversationUnavailable, "conversation unavailable", nil))
		return
	}
	count, err := h.Conversation.ActiveRepositorySessionCount(c.Request.Context(), p.ID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"repository": p, "activeSessions": count})
}

// CreateRepository handles POST /api/repositories.
func (h *Handlers) CreateRepository(c *gin.Context) {
	user, ok := h.repositoryUser(c)
	if !ok {
		return
	}
	in, ok := decodeObject[repositoryapi.Input](c.Request.Body)
	if !ok {
		writeError(c, errInvalidRequestBody)
		return
	}
	p, err := h.Repositories.Create(*in, user)
	if err != nil {
		writeError(c, err)
		return
	}
	h.recordRepositoryAudit(c, p.ID, "create repository", p.Name)
	c.JSON(http.StatusOK, p)
}

// UpdateRepository handles PUT /api/repositories/:id.
func (h *Handlers) UpdateRepository(c *gin.Context) {
	if _, ok := h.repositoryUser(c); !ok {
		return
	}
	in, ok := decodeObject[repositoryapi.Input](c.Request.Body)
	if !ok {
		writeError(c, errInvalidRequestBody)
		return
	}
	p, err := h.Repositories.Update(c.Param("id"), *in)
	if err != nil {
		writeError(c, err)
		return
	}
	h.recordRepositoryAudit(c, p.ID, "update repository", p.Name)
	c.JSON(http.StatusOK, p)
}

// DeleteRepository handles DELETE /api/repositories/:id.
func (h *Handlers) DeleteRepository(c *gin.Context) {
	user, ok := h.repositoryUser(c)
	if !ok {
		return
	}
	id := c.Param("id")
	if err := h.Repositories.Delete(c.Request.Context(), id, user); err != nil {
		writeError(c, err)
		return
	}
	h.recordRepositoryAudit(c, id, "delete repository", "")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handlers) recordRepositoryAudit(c *gin.Context, id, summary, name string) {
	h.recordAudit(auditapi.Record{
		Actor: h.auditActorFromContext(c), Action: auditapi.AuditActionInstallationConfig,
		ResourceType: "repository", ResourceID: id, Outcome: string(auditapi.AuditOutcomeOK),
		Summary: summary, Payload: map[string]any{"name": name},
	})
}
