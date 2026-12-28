package httpapi

import (
	"context"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
)

// Handlers binds the project repository service to shared HTTP policies.
type Handlers struct {
	Transport
	Repositories repositoryapi.Repositories
}

type Transport struct {
	User        func(*gin.Context) (string, bool)
	Count       func(context.Context, string) (int, error)
	Decode      func(io.Reader) (*repositoryapi.Input, bool)
	InvalidBody error
	WriteError  func(*gin.Context, error)
	Audit       func(*gin.Context, string, string, string)
}

func (h Handlers) repositoryUser(c *gin.Context) (string, bool) {
	if h.Repositories == nil {
		h.WriteError(c, apperr.New(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "repository catalog unavailable", nil))
		return "", false
	}
	return h.User(c)
}

// ListRepositories handles GET /api/repositories.
func (h Handlers) ListRepositories(c *gin.Context) {
	if _, ok := h.repositoryUser(c); !ok {
		return
	}
	rows, err := h.Repositories.List()
	if err != nil {
		h.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, rows)
}

// GetRepository handles GET /api/repositories/:id.
func (h Handlers) GetRepository(c *gin.Context) {
	if _, ok := h.repositoryUser(c); !ok {
		return
	}
	p, err := h.Repositories.Get(c.Param("id"))
	if err != nil {
		h.WriteError(c, err)
		return
	}
	count, err := h.Count(c.Request.Context(), p.ID)
	if err != nil {
		h.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"repository": p, "activeSessions": count})
}

// CreateRepository handles POST /api/repositories.
func (h Handlers) CreateRepository(c *gin.Context) {
	user, ok := h.repositoryUser(c)
	if !ok {
		return
	}
	in, ok := h.Decode(c.Request.Body)
	if !ok {
		h.WriteError(c, h.InvalidBody)
		return
	}
	p, err := h.Repositories.Create(*in, user)
	if err != nil {
		h.WriteError(c, err)
		return
	}
	h.Audit(c, p.ID, "create repository", p.Name)
	c.JSON(http.StatusOK, p)
}

// UpdateRepository handles PUT /api/repositories/:id.
func (h Handlers) UpdateRepository(c *gin.Context) {
	if _, ok := h.repositoryUser(c); !ok {
		return
	}
	in, ok := h.Decode(c.Request.Body)
	if !ok {
		h.WriteError(c, h.InvalidBody)
		return
	}
	p, err := h.Repositories.Update(c.Param("id"), *in)
	if err != nil {
		h.WriteError(c, err)
		return
	}
	h.Audit(c, p.ID, "update repository", p.Name)
	c.JSON(http.StatusOK, p)
}

// DeleteRepository handles DELETE /api/repositories/:id.
func (h Handlers) DeleteRepository(c *gin.Context) {
	user, ok := h.repositoryUser(c)
	if !ok {
		return
	}
	id := c.Param("id")
	if err := h.Repositories.Delete(c.Request.Context(), id, user); err != nil {
		h.WriteError(c, err)
		return
	}
	h.Audit(c, id, "delete repository", "")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
