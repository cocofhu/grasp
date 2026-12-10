// Package apikey provides Bearer API Key authentication for /v1/* routes.
package apikey

import (
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/identity/api"
	"github.com/cocofhu/grasp/internal/lang"

	"github.com/gin-gonic/gin"
)

// ContextKey is the Gin context key for the workflow ID bound to the API key.
const ContextKey = "api_key_workflow_id"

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
		wfID, ok := svc.ValidateBearer(c.Request.Context(), token)
		if !ok {
			writeAuthError(c, apperr.New(http.StatusUnauthorized, apperr.AuthenticationRequired, "unauthorized", nil))
			c.Abort()
			return
		}
		c.Set(ContextKey, wfID)
		c.Next()
	}
}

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
