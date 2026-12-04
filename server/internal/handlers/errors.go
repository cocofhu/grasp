package handlers

import (
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/gin-gonic/gin"
)

// writeError writes a coded error with its own status, or err's text as a 500.
func writeError(c *gin.Context, err error) {
	writeErrorStatus(c, http.StatusInternalServerError, err)
}

// writeErrorStatus is writeError with the status used for uncoded errors.
// errorLogger skips 4xx without c.Errors, so only server faults are attached.
func writeErrorStatus(c *gin.Context, status int, err error) {
	var failure *apperr.Error
	if errors.As(err, &failure) {
		c.JSON(failure.Status, failure.Response())
		return
	}
	if status >= http.StatusInternalServerError {
		_ = c.Error(err)
	}
	c.JSON(status, gin.H{"error": err.Error()})
}
