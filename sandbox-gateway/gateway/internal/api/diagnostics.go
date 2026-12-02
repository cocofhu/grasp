package api

import (
	"net/http"
	"regexp"
	"strconv"

	"sandbox-gateway/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

var diagnosticRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

func diagnosticRequest(c *gin.Context) {
	id := c.GetHeader("X-Request-ID")
	if !diagnosticRequestID.MatchString(id) {
		id = uuid.NewString()
	}
	c.Header("X-Request-ID", id)
	c.Request = c.Request.WithContext(service.WithDiagnosticRequestID(c.Request.Context(), id))
	c.Next()
}

func (h *Handler) Events(c *gin.Context) {
	after, err := strconv.ParseUint(c.DefaultQuery("after", "0"), 10, 63)
	limit, limitErr := strconv.Atoi(c.DefaultQuery("limit", "500"))
	if err != nil || limitErr != nil || limit < 1 || limit > 1000 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid event cursor"})
		return
	}
	page, err := h.svc.DiagnosticEvents(c.Request.Context(), c.Param("id"), after, limit)
	if err != nil {
		h.notFoundOr500(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}
