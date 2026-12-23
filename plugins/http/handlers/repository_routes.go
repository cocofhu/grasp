package handlers

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	repositoryhttp "github.com/cocofhu/grasp/plugins/projects/repositories/httpapi"
)

func (h *Handlers) RepositoryRoutes() repositoryhttp.Config {
	return repositoryhttp.Config{
		Repositories: func() repositoryapi.Repositories { return h.Repositories }, User: h.sessionUser, Decode: decodeObject[repositoryapi.Input],
		InvalidBody: errInvalidRequestBody, WriteError: writeError, Audit: h.recordRepositoryAudit,
		Count: func(ctx context.Context, id string) (int, error) {
			if h.Conversation == nil {
				return 0, apperr.New(http.StatusServiceUnavailable, conversationcodes.ConversationUnavailable, "conversation unavailable", nil)
			}
			return h.Conversation.ActiveRepositorySessionCount(ctx, id)
		},
	}
}

func (h *Handlers) recordRepositoryAudit(c *gin.Context, id, summary, name string) {
	h.recordAudit(auditapi.Record{
		Actor: h.auditActorFromContext(c), Action: auditapi.AuditActionInstallationConfig,
		ResourceType: "repository", ResourceID: id, Outcome: string(auditapi.AuditOutcomeOK),
		Summary: summary, Payload: map[string]any{"name": name},
	})
}
