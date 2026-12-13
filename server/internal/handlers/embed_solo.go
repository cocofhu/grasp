package handlers

import (
	"net/http"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/handlers/internal/workflowchat"
	"github.com/cocofhu/grasp/internal/models"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

var errEmbedSessionInvalid = apperr.New(http.StatusUnauthorized, apperr.EmbedSessionInvalid, "The embedded session has expired or is invalid. Reopen the preview", nil)

const soloEmbedProtocol = "grasp-solo-embed"

// CreateSoloEmbedTicket binds the drawer to the owned session's current
// sandbox. The run ID is also the credential scope of the preview injector.
func (h *Handlers) CreateSoloEmbedTicket(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	if h.Embed == nil || h.Preview == nil {
		writeError(c, errEmbedUnavailable)
		return
	}
	sb, err := h.Solo.SandboxResources(c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	if _, active := h.Preview.SoloPreviewSession(sb.RunID, user); !active || h.directPreviewOrigin(sb.RunID, "solo") == "" {
		writeError(c, apperr.New(http.StatusConflict, apperr.DirectPreviewUnavailable, "no active direct preview", nil))
		return
	}
	if access, ok := workflowchat.From(c); ok {
		user = access.Actor
	}
	h.issueEmbedTicket(c, shareapi.EmbedClaims{
		Kind: shareapi.EmbedSolo, RunID: sb.RunID, NodeID: "solo",
		Username: user, GraspOrigin: h.embedGraspOrigin(c),
	})
}

func (h *Handlers) authorizeSoloEmbed(c *gin.Context, token string) (*shareapi.EmbedClaims, sandboxapi.PreviewBinding) {
	c.Header("Cache-Control", "no-store")
	runID := c.Param("runId")
	if h.Solo != nil && h.Embed != nil && h.Preview != nil {
		if claims, ok := h.Embed.LookupSession(c.Request.Context(), token); ok && claims.Kind == shareapi.EmbedSolo && claims.RunID == runID && claims.NodeID == models.SoloNodeID {
			isAdmin := func(actor string) bool { return h.isWorkflowAdmin(c, actor) }
			if sb, owner, active := workflowchat.BindDrawer(c, runID, claims.Username, h.Runs.Get, isAdmin, h.Preview.SoloPreviewSession); active {
				c.Set(soloEmbedUserKey, owner)
				c.Params = append(c.Params, gin.Param{Key: "id", Value: sb.ThreadID})
				return claims, sb
			}
		}
	}
	c.Abort()
	writeLegacyError(c, errEmbedSessionInvalid, "invalid_session", nil)
	return nil, sandboxapi.PreviewBinding{}
}

// AuthorizeSoloEmbed is used only by the drawer's allowlisted Solo routes.
func (h *Handlers) AuthorizeSoloEmbed(c *gin.Context) {
	if claims, _ := h.authorizeSoloEmbed(c, bearer(c.GetHeader("Authorization"))); claims != nil {
		c.Next()
		if access, ok := workflowchat.From(c); ok {
			workflowchat.AuditOverride(c, access, h.recordAudit)
		}
	}
}

func (h *Handlers) SoloEmbedChat(c *gin.Context) {
	// WebSocket in a browser cannot set Authorization. Pass the token in a
	// request subprotocol and only echo the fixed protocol name.
	protocols := websocket.Subprotocols(c.Request)
	if !sameOriginRequest(c) || len(protocols) != 2 || protocols[0] != soloEmbedProtocol {
		writeLegacyError(c, errEmbedSessionInvalid, "invalid_session", nil)
		return
	}
	claims, sb := h.authorizeSoloEmbed(c, protocols[1])
	if claims == nil {
		return
	}
	u := upgrader
	u.Subprotocols = []string{soloEmbedProtocol}
	h.serveSoloChat(c, c.GetString(soloEmbedUserKey), u, claims.ExpiresAt, sb.ID)
}

func (h *Handlers) SoloEmbedArtifacts(c *gin.Context) {
	runID := c.Param("runId")
	c.JSON(http.StatusOK, gin.H{"artifacts": h.Arts.ByRunWithContent(c.Request.Context(), runID)})
}

func (h *Handlers) SoloEmbedAttachment(c *gin.Context) {
	id := c.Param("blobId")
	if !h.Solo.MessageHasAttachment(c.Param("id"), c.Param("messageId"), "blob:"+id) {
		writeError(c, apperr.New(http.StatusNotFound, apperr.AttachmentNotFound, "attachment not found", nil))
		return
	}
	h.serveBlob(c, id)
}
