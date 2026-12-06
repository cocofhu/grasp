package handlers

import (
	"errors"
	"gorm.io/gorm"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"
	"github.com/gin-gonic/gin"
)

func (h *Handlers) diagnosticUser(c *gin.Context) (string, bool) {
	if c.GetString(soloEmbedUserKey) != "" {
		writeError(c, apperr.New(http.StatusForbidden, apperr.DiagnosticsForbidden, "shared views cannot export diagnostics", nil))
		return "", false
	}
	return h.soloReady(c)
}

func (h *Handlers) PreviewSoloDiagnostics(c *gin.Context) {
	user, ok := h.diagnosticUser(c)
	if !ok {
		return
	}
	preview, err := h.Solo.PreviewDiagnostics(c.Request.Context(), c.Param("id"), user)
	if err != nil {
		writeDiagnosticError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, preview)
}

func (h *Handlers) ExportSoloDiagnostics(c *gin.Context) {
	user, ok := h.diagnosticUser(c)
	if !ok {
		return
	}
	h.exportDiagnosticArchive(c, "solo_session", func(include bool) (*services.DiagnosticsDownload, error) {
		return h.Solo.ExportDiagnostics(c.Request.Context(), c.Param("id"), user, include)
	})
}
func (h *Handlers) PreviewRunDiagnostics(c *gin.Context) {
	p, err := h.Sbx.PreviewRunDiagnostics(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeDiagnosticError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, p)
}
func (h *Handlers) ExportRunDiagnostics(c *gin.Context) {
	h.exportDiagnosticArchive(c, "run", func(include bool) (*services.DiagnosticsDownload, error) {
		return h.Sbx.ExportRunDiagnostics(c.Request.Context(), c.Param("id"), include)
	})
}

func (h *Handlers) exportDiagnosticArchive(c *gin.Context, resource string, build func(bool) (*services.DiagnosticsDownload, error)) {
	content := c.DefaultQuery("content", "0")
	if content != "0" && content != "1" {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.DiagnosticsInvalidOptions, "invalid diagnostic export options", nil))
		return
	}
	id := c.Param("id")
	start := time.Now()
	download, err := build(content == "1")
	if err != nil {
		var solo *services.SoloError
		if (errors.As(err, &solo) && solo.Status >= 429) || (resource == "run" && !errors.Is(err, gorm.ErrRecordNotFound)) {
			h.recordDiagnosticAudit(c, resource, id, content == "1", start, models.AuditOutcomeFail, nil)
		}
		if c.Request.Context().Err() == nil {
			writeDiagnosticError(c, err)
		}
		return
	}
	defer download.Close()
	h.recordDiagnosticAudit(c, resource, id, content == "1", start, models.AuditOutcomeOK, download)
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", contentDispositionAttachment(download.Filename))
	c.Header("Cache-Control", "no-store")
	// This is a freshly generated snapshot, not a stable resource that can
	// be resumed by requesting a byte range from another export.
	c.Request.Header.Del("Range")
	http.ServeContent(c.Writer, c.Request, download.Filename, time.Time{}, download.File)
}

func writeDiagnosticError(c *gin.Context, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(c, errRunNotFound)
		return
	}
	var solo *services.SoloError
	if errors.As(err, &solo) {
		writeError(c, err)
		return
	}
	writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.DiagnosticsUnavailable, "cannot generate diagnostic archive", nil))
}

func (h *Handlers) recordDiagnosticAudit(c *gin.Context, resource, id string, include bool, start time.Time, outcome string, d *services.DiagnosticsDownload) {
	payload := map[string]any{"includeContent": include, "durationMs": time.Since(start).Milliseconds()}
	if d != nil {
		if stat, err := d.File.Stat(); err == nil {
			payload["bytes"] = stat.Size()
		}
		states := make(map[string]string, len(d.Sources))
		for _, source := range d.Sources {
			states[source.ID] = source.Status
		}
		payload["sources"] = states
	}
	action, summary, runID := models.AuditActionSoloDiagnostics, "export solo diagnostics", ""
	if resource == "run" {
		action, summary, runID = models.AuditActionRunDiagnostics, "export run diagnostics", id
	}
	h.recordAudit(services.AuditRecord{
		Actor: h.auditActorFromContext(c), Action: action, RunID: runID,
		ResourceType: resource, ResourceID: id, Outcome: outcome,
		Summary: summary, Payload: payload,
	})
}
