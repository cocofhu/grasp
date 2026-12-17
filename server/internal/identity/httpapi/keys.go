package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/identity/api"
	"github.com/cocofhu/grasp/internal/workflow/keyowner"
	"github.com/gin-gonic/gin"
)

const (
	keyStatusOK      = "ok"
	keyStatusRevoked = "revoked"
)

// KeyHandlers adapts the existing key routes to the owning Identity contracts.
type KeyHandlers struct {
	WorkflowKeys       api.WorkflowAPIKeys
	SSHKeys            api.SSHKeys
	WorkflowExists     func(string) bool
	Username           func(*gin.Context) (string, bool)
	WriteError         func(*gin.Context, error)
	WriteErrorStatus   func(*gin.Context, int, error)
	MissingWorkflow    *apperr.Error
	InvalidRequestBody *apperr.Error
}

type createAPIKeyBody struct {
	Name string `json:"name"`
}

func (h KeyHandlers) ListAPIKeys(c *gin.Context) {
	workflowID := c.Param("id")
	if !h.WorkflowExists(workflowID) {
		h.WriteError(c, h.MissingWorkflow)
		return
	}
	keys := h.WorkflowKeys.List(c.Request.Context(), workflowID)
	out := make([]gin.H, 0, len(keys))
	for _, key := range keys {
		out = append(out, gin.H{
			"id":         key.ID,
			"name":       key.Name,
			"key_prefix": key.KeyPrefix,
			"created_at": key.CreatedAt,
		})
	}
	c.JSON(http.StatusOK, out)
}

func (h KeyHandlers) CreateAPIKey(c *gin.Context) {
	workflowID := c.Param("id")
	if !h.WorkflowExists(workflowID) {
		h.WriteError(c, h.MissingWorkflow)
		return
	}
	var body createAPIKeyBody
	if err := c.ShouldBindJSON(&body); err != nil {
		h.WriteError(c, h.InvalidRequestBody)
		return
	}
	var creator string
	if h.Username != nil {
		creator, _ = h.Username(c)
	}
	result, err := h.WorkflowKeys.Create(c.Request.Context(), workflowID, body.Name, creator)
	if err != nil {
		if errors.Is(err, keyowner.ErrNotFound) {
			h.WriteError(c, h.MissingWorkflow)
			return
		}
		h.WriteErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"id":         result.Key.ID,
		"name":       result.Key.Name,
		"key":        result.Plaintext,
		"key_prefix": result.Key.KeyPrefix,
		"created_at": result.Key.CreatedAt,
	})
}

func (h KeyHandlers) RevokeAPIKey(c *gin.Context) {
	if !h.WorkflowKeys.Revoke(c.Request.Context(), c.Param("id"), c.Param("keyId")) {
		h.WriteError(c, apperr.New(http.StatusNotFound, apperr.APIKeyNotFound, "The API key was not found", nil))
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": keyStatusRevoked})
}

type addSSHKeyBody struct {
	Name      string `json:"name"`
	PublicKey string `json:"publicKey"`
}

func (h KeyHandlers) ListSSHKeys(c *gin.Context) {
	username, ok := h.sshKeyUser(c)
	if !ok {
		return
	}
	keys, err := h.SSHKeys.List(c.Request.Context(), username)
	if err != nil {
		h.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"keys": keys})
}

func (h KeyHandlers) AddSSHKey(c *gin.Context) {
	username, ok := h.sshKeyUser(c)
	if !ok {
		return
	}
	var body addSSHKeyBody
	if err := c.ShouldBindJSON(&body); err != nil {
		h.WriteError(c, h.InvalidRequestBody)
		return
	}
	key, err := h.SSHKeys.Add(c.Request.Context(), username, body.Name, body.PublicKey)
	if err != nil {
		h.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, key)
}

func (h KeyHandlers) DeleteSSHKey(c *gin.Context) {
	username, ok := h.sshKeyUser(c)
	if !ok {
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		h.WriteError(c, apperr.New(http.StatusBadRequest, apperr.SSHKeyIDInvalid, "invalid id", nil))
		return
	}
	if err := h.SSHKeys.Delete(c.Request.Context(), username, uint(id)); err != nil {
		h.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": keyStatusOK})
}

func (h KeyHandlers) sshKeyUser(c *gin.Context) (string, bool) {
	if h.SSHKeys == nil {
		h.WriteError(c, apperr.New(http.StatusServiceUnavailable, apperr.SSHKeysUnavailable, "ssh keys unavailable", nil))
		return "", false
	}
	return h.Username(c)
}
