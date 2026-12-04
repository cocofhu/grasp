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
		failure = apperr.Wrap(err, http.StatusInternalServerError, apperr.InternalError, err.Error(), nil)
	}
	c.JSON(failure.Status, failure.Response())
}
