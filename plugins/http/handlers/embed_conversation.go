package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentloopcodes "github.com/cocofhu/grasp/plugins/agent-loop/api/errcodes"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
	shareapi "github.com/cocofhu/grasp/plugins/identity/share/api"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

var errEmbedSessionInvalid = apperr.New(http.StatusUnauthorized, identitycodes.EmbedSessionInvalid, "The embedded session has expired or is invalid. Reopen the preview", nil)

const conversationEmbedProtocol = "grasp-conversation-embed"

// CreateConversationEmbedTicket grants drawer access only to the owned conversation.
func (h *Handlers) CreateConversationEmbedTicket(c *gin.Context) {
	if !h.requireWeb(c) {
		return
	}
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	if h.Embed == nil || h.Preview == nil {
		writeError(c, errEmbedUnavailable)
		return
	}
	sb, err := h.Conversation.SandboxResources(c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	if _, active := h.Preview.ConversationPreviewSession(sb.SessionID, user); !active || h.directPreviewOrigin(sb.SessionID) == "" {
		writeError(c, apperr.New(http.StatusConflict, agentloopcodes.DirectPreviewUnavailable, "no active direct preview", nil))
		return
	}
	h.issueEmbedTicket(c, shareapi.EmbedClaims{
		Kind: shareapi.EmbedConversation, SessionID: sb.SessionID,
		Username: user, GraspOrigin: h.embedGraspOrigin(c),
	})
}

func (h *Handlers) authorizeConversationEmbed(c *gin.Context, token string) (*shareapi.EmbedClaims, sandboxapi.PreviewBinding) {
	c.Header("Cache-Control", "no-store")
	sessionID := c.Param("sessionId")
	if h.Conversation != nil && h.Embed != nil && h.Preview != nil {
		if claims, ok := h.Embed.LookupSession(c.Request.Context(), token); ok && claims.Kind == shareapi.EmbedConversation && claims.SessionID == sessionID {
			if sb, active := h.Preview.ConversationPreviewSession(sessionID, claims.Username); active {
				c.Set(conversationEmbedUserKey, claims.Username)
				c.Params = append(c.Params, gin.Param{Key: "id", Value: sb.SessionID})
				return claims, sb
			}
		}
	}
	c.Abort()
	writeError(c, errEmbedSessionInvalid)
	return nil, sandboxapi.PreviewBinding{}
}

// AuthorizeConversationEmbed is used only by the drawer's allowlisted Conversation routes.
func (h *Handlers) AuthorizeConversationEmbed(c *gin.Context) {
	if !h.requireWeb(c) {
		return
	}
	if claims, _ := h.authorizeConversationEmbed(c, bearer(c.GetHeader("Authorization"))); claims != nil {
		c.Next()
	}
}

func (h *Handlers) ConversationEmbedChat(c *gin.Context) {
	if !h.requireWeb(c) {
		return
	}
	// WebSocket in a browser cannot set Authorization. Pass the token in a
	// request subprotocol and only echo the fixed protocol name.
	protocols := websocket.Subprotocols(c.Request)
	if !sameOriginRequest(c) || len(protocols) != 2 || protocols[0] != conversationEmbedProtocol {
		writeError(c, errEmbedSessionInvalid)
		return
	}
	claims, sb := h.authorizeConversationEmbed(c, protocols[1])
	if claims == nil {
		return
	}
	u := upgrader
	u.Subprotocols = []string{conversationEmbedProtocol}
	h.serveConversationChat(c, c.GetString(conversationEmbedUserKey), u, claims.ExpiresAt, sb.ID)
}

func (h *Handlers) ConversationEmbedArtifacts(c *gin.Context) {
	arts, err := h.Arts.BySession(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeError(c, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "failed to load artifacts", nil))
		return
	}
	c.JSON(http.StatusOK, gin.H{"artifacts": arts})
}

func (h *Handlers) ConversationEmbedAttachment(c *gin.Context) {
	id := c.Param("blobId")
	if !h.Conversation.MessageHasAttachment(c.Param("id"), c.Param("messageId"), "blob:"+id) {
		writeError(c, apperr.New(http.StatusNotFound, conversationcodes.AttachmentNotFound, "attachment not found", nil))
		return
	}
	h.serveBlob(c, id)
}
