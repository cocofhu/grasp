// Package apikey provides Bearer API Key authentication for /v1/* routes.
package apikey

import (
	"context"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/identity/api"
	"github.com/cocofhu/grasp/internal/lang"

	"github.com/gin-gonic/gin"
)

// ContextKey is the Gin context key for the workflow ID bound to the API key.
const ContextKey = "api_key_workflow_id"

const keyCreatorContextKey = "api_key_creator"

type bearerWithCreator interface {
	ValidateBearerWithCreator(context.Context, string) (workflowID, creator string, ok bool)
}

// Middleware validates Authorization: Bearer {key} and injects workflow_id.
// Auth failures always return 401 without leaking whether the key exists.
func Middleware(svc api.WorkflowBearerValidator) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := c.GetHeader("Authorization")
		if !strings.HasPrefix(strings.ToLower(raw), "bearer ") {
			writeAuthError(c, apperr.New(http.StatusUnauthorized, apperr.AuthenticationRequired, "unauthorized", nil))
			c.Abort()
			return
		}
		token := strings.TrimSpace(raw[7:])
		wfID, creator, ok := validate(c.Request.Context(), svc, token)
		if !ok {
			writeAuthError(c, apperr.New(http.StatusUnauthorized, apperr.AuthenticationRequired, "unauthorized", nil))
			c.Abort()
			return
		}
		c.Set(ContextKey, wfID)
		c.Set(keyCreatorContextKey, creator)
		c.Next()
	}
}

func validate(ctx context.Context, svc api.WorkflowBearerValidator, token string) (string, string, bool) {
	if validator, ok := svc.(bearerWithCreator); ok {
		return validator.ValidateBearerWithCreator(ctx, token)
	}
	workflowID, ok := svc.ValidateBearer(ctx, token)
	return workflowID, "", ok
}

// Creator is the authenticated API key's creator, when recorded.
func Creator(c *gin.Context) string { return c.GetString(keyCreatorContextKey) }

func writeAuthError(c *gin.Context, failure *apperr.Error) {
	c.JSON(failure.Status, failure.Response(lang.FromAcceptLanguage(c.GetHeader("Accept-Language"))))
}

// WorkflowID returns the workflow ID from context (set by Middleware).
func WorkflowID(c *gin.Context) (string, bool) {
	v, ok := c.Get(ContextKey)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok && s != ""
}
