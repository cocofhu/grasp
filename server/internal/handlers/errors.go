package handlers

import (
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/gin-gonic/gin"
)

func writeError(c *gin.Context, err error) {
	var failure *apperr.Error
	if !errors.As(err, &failure) {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(failure.Status, failure.Response())
}
