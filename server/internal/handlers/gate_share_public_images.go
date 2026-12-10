package handlers

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/models"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
	"github.com/gin-gonic/gin"
)

var errImageNotFound = apperr.New(http.StatusNotFound, apperr.ImageNotFound, "The image was not found", nil)

// PublicGateImage streams one dialogue image by opaque index for a valid share
// or embed credential. Indexes only resolve inside this dialogue's turns +
// in-flight session images (never arbitrary blob ids).
func (h *Handlers) PublicGateImage(c *gin.Context) {
	applyPublicSecurityHeaders(c)
	if !h.publicRateLimit(c, gateshare.RateBucketPreview) {
		return
	}
	if h.ShareApprovals == nil || h.Eng == nil {
		writeLegacyError(c, apperr.New(http.StatusServiceUnavailable, apperr.ShareUnavailable, "The sharing service is unavailable", nil), "unavailable", nil)
		return
	}
	token := strings.TrimSpace(c.GetHeader(headerShareToken))
	if token == "" {
		token = strings.TrimSpace(c.Query("token"))
	}
	if token == "" || !gateshare.ValidCredentialShape(token) {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return
	}
	lookup, st, err := h.ShareApprovals.LookupByToken(c.Request.Context(), token)
	if err != nil || lookup == nil || st == shareapi.StateNone {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return
	}
	if st != shareapi.StateActive {
		c.JSON(http.StatusOK, gin.H{"status": st})
		return
	}
	idx, err := strconv.Atoi(strings.TrimSpace(c.Param("index")))
	if err != nil || idx < 0 {
		writeLegacyError(c, apperr.New(http.StatusBadRequest, apperr.ImageIndexInvalid, "The image index is invalid", nil), "invalid_index", nil)
		return
	}
	visitor := strings.TrimSpace(c.GetHeader(headerShareVisitor))
	if visitor == "" {
		visitor = strings.TrimSpace(c.Query("v"))
	}
	lane, ok := h.publicLane(c.Request.Context(), token, lookup, visitor)
	if !ok {
		writePublicError(c, errPublicVisitorRequired, nil)
		return
	}
	img, ok := h.resolvePublicDialogueImage(lookup, lane, idx)
	if !ok {
		writeLegacyError(c, errImageNotFound, "not_found", nil)
		return
	}
	h.writePublicPromptImage(c, img)
}

func (h *Handlers) resolvePublicDialogueImage(lookup *shareapi.Lookup, lane string, index int) (models.PromptImage, bool) {
	if lookup == nil || index < 0 {
		return models.PromptImage{}, false
	}
	producerID := h.publicDialogueProducerID(lookup)
	if producerID == "" {
		producerID = strings.TrimSpace(lookup.Link.NodeID)
	}
	turns := h.publicLaneTurns(lookup, producerID, lane)
	active, queue := h.publicLaneQueue(lookup.Link.RunID, producerID, lane)
	catalog := gateshare.DialogueImageCatalog(turns, active, queue)
	if index >= len(catalog) {
		return models.PromptImage{}, false
	}
	return catalog[index], true
}

func (h *Handlers) writePublicPromptImage(c *gin.Context, img models.PromptImage) {
	ref := strings.TrimSpace(img.Ref)
	if ref != "" {
		parsed, err := blob.ParseRef(ref)
		if err != nil || h.Blobs == nil {
			writeLegacyError(c, errImageNotFound, "not_found", nil)
			return
		}
		rc, meta, err := h.Blobs.Open(c.Request.Context(), parsed)
		if err != nil {
			writeLegacyError(c, errImageNotFound, "not_found", nil)
			return
		}
		defer func() { _ = rc.Close() }()

		if meta.MimeType == "" {
			meta.MimeType = img.MimeType
		}
		if meta.Name == "" {
			meta.Name = img.Name
		}
		c.Header("Cache-Control", "private, max-age=60")
		writeAttachmentContent(c, rc, meta)
		return
	}

	data := strings.TrimSpace(img.Data)
	if data == "" {
		writeLegacyError(c, errImageNotFound, "not_found", nil)
		return
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		writeLegacyError(c, errImageNotFound, "not_found", nil)
		return
	}
	c.Header("Cache-Control", "private, max-age=60")
	writeAttachmentContent(c, bytes.NewReader(raw), blob.Meta{MimeType: img.MimeType, Name: img.Name, Size: int64(len(raw))})
}
