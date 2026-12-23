package httpapi

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
)

const (
	keyStatusOK      = "ok"
	keyStatusRevoked = "revoked"
)

// KeyHandlers adapts the existing key routes to the owning Identity contracts.
type KeyHandlers struct {
	SSHKeys            api.SSHKeys
	Username           func(*gin.Context) (string, bool)
	WriteError         func(*gin.Context, error)
	WriteErrorStatus   func(*gin.Context, int, error)
	InvalidRequestBody *apperr.Error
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
		h.WriteError(c, apperr.New(http.StatusBadRequest, identitycodes.SSHKeyIDInvalid, "invalid id", nil))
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
		h.WriteError(c, apperr.New(http.StatusServiceUnavailable, identitycodes.SSHKeysUnavailable, "ssh keys unavailable", nil))
		return "", false
	}
	return h.Username(c)
}
