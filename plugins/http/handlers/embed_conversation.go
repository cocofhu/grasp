package handlers

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	"github.com/cocofhu/grasp/plugins/http/mount"
)

func (h *Handlers) drawerHost() mount.DrawerHost {
	return mount.DrawerHost{
		OwnedSession: h.ownedPreviewSession,
		DirectOrigin: h.directPreviewOrigin,
		WriteError:   writeError,
		PreviewSession: func(sessionID, user string) (uint, bool) {
			if h.Preview == nil || h.Conversation == nil {
				return 0, false
			}
			sb, ok := h.Preview.ConversationPreviewSession(sessionID, user)
			return sb.ID, ok && sb.SessionID == sessionID
		},
		ServeChat: func(c *gin.Context, user, protocol string, expiry time.Time, sandboxID uint) {
			u := upgrader
			u.Subprotocols = []string{protocol}
			h.serveConversationChat(c, user, u, expiry, sandboxID)
		},
	}
}

func (h *Handlers) ownedPreviewSession(c *gin.Context) (string, string, bool) {
	user, ok := h.conversationReady(c)
	if !ok {
		return "", "", false
	}
	sb, err := h.Conversation.SandboxResources(c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return "", "", false
	}
	return sb.SessionID, user, true
}

func (h *Handlers) ConversationEmbedAttachment(c *gin.Context) {
	id := c.Param("blobId")
	if !h.Conversation.MessageHasAttachment(c.Param("id"), c.Param("messageId"), "blob:"+id) {
		writeError(c, apperr.New(http.StatusNotFound, conversationcodes.AttachmentNotFound, "attachment not found", nil))
		return
	}
	h.serveBlob(c, id)
}
