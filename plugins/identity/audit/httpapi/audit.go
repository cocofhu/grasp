// Package httpapi serves the installation audit timeline and exports.
package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
)

var errAuditUnavailable = apperr.New(http.StatusServiceUnavailable, identitycodes.AuditUnavailable, "audit unavailable", nil)

// auditExportFormat selects the output representation for an audit export.
//
//grasp:enum
type auditExportFormat string

const (
	auditExportFormatJSON auditExportFormat = "json"
	auditExportFormatText auditExportFormat = "text"
	auditExportFormatTxt  auditExportFormat = "txt"
)

func (h *handlers) requireAuditAccess(c *gin.Context) bool {
	if !h.CanView(c) {
		h.WriteError(c, apperr.New(http.StatusForbidden, identitycodes.AuditViewDenied, "forbidden: cannot view audit", nil))
		return false
	}
	return true
}

func (h *handlers) parseAuditListFilter(c *gin.Context) (auditapi.Filter, bool) {
	from, to := timeWindow(c.DefaultQuery("time", "24h"))
	// Optional explicit from/to override window presets.
	if raw := strings.TrimSpace(c.Query("from")); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			h.WriteError(c, apperr.New(http.StatusBadRequest, identitycodes.AuditFromInvalid, "invalid from (RFC3339)", nil))
			return auditapi.Filter{}, false
		}
		from = &t
	}
	if raw := strings.TrimSpace(c.Query("to")); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			h.WriteError(c, apperr.New(http.StatusBadRequest, identitycodes.AuditToInvalid, "invalid to (RFC3339)", nil))
			return auditapi.Filter{}, false
		}
		to = &t
	}
	page, size, ok := h.Page(c)
	if !ok {
		return auditapi.Filter{}, false
	}
	return auditapi.Filter{
		From:       from,
		To:         to,
		Actor:      c.Query("actor"),
		CallerKind: c.Query("callerKind"),
		Action:     c.Query("action"),
		Resource:   c.Query("resource"),
		SessionID:  c.Query("sessionId"),
		Search:     c.Query("search"),
		Page:       page,
		PageSize:   size,
	}, true
}

// parseAuditFacetsFilter parses time (+ optional sessionId / from / to) for facets.
// Action-namespace cascade is no longer used.
func (h *handlers) parseAuditFacetsFilter(c *gin.Context) (auditapi.Filter, bool) {
	from, to := timeWindow(c.DefaultQuery("time", "24h"))
	if raw := strings.TrimSpace(c.Query("from")); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			h.WriteError(c, apperr.New(http.StatusBadRequest, identitycodes.AuditFromInvalid, "invalid from (RFC3339)", nil))
			return auditapi.Filter{}, false
		}
		from = &t
	}
	if raw := strings.TrimSpace(c.Query("to")); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			h.WriteError(c, apperr.New(http.StatusBadRequest, identitycodes.AuditToInvalid, "invalid to (RFC3339)", nil))
			return auditapi.Filter{}, false
		}
		to = &t
	}
	return auditapi.Filter{
		From:      from,
		To:        to,
		SessionID: c.Query("sessionId"),
	}, true
}

// listFacets returns Session / resource options for dual-mode filters.
// GET /api/installation/audit/facets
func (h *handlers) listFacets(c *gin.Context) {
	svc := h.Service()
	if svc == nil {
		h.WriteError(c, errAuditUnavailable)
		return
	}
	if !h.requireAuditAccess(c) {
		return
	}
	f, ok := h.parseAuditFacetsFilter(c)
	if !ok {
		return
	}
	facets, err := svc.ListFacets(f)
	if err != nil {
		h.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, facets)
}

// list returns a paginated audit timeline.
// GET /api/installation/audit
func (h *handlers) list(c *gin.Context) {
	svc := h.Service()
	if svc == nil {
		h.WriteError(c, errAuditUnavailable)
		return
	}
	if !h.requireAuditAccess(c) {
		return
	}
	f, ok := h.parseAuditListFilter(c)
	if !ok {
		return
	}
	items, total, err := svc.ListPage(f)
	if err != nil {
		h.WriteError(c, err)
		return
	}
	stats, err := svc.CountStats(f)
	if err != nil {
		h.WriteError(c, err)
		return
	}
	resp := h.Envelope(items, int(total), f.Page, f.PageSize)
	resp["stats"] = gin.H{
		"total": stats.Total,
		"mcp":   stats.MCP,
		"fail":  stats.Fail,
	}
	c.JSON(http.StatusOK, resp)
}

// export exports matching audit events as JSON or plain text and
// records an audit.export meta-event on success.
// GET /api/installation/audit/export?format=json|text
func (h *handlers) export(c *gin.Context) {
	svc := h.Service()
	if svc == nil {
		h.WriteError(c, errAuditUnavailable)
		return
	}
	if !h.requireAuditAccess(c) {
		return
	}
	format := strings.ToLower(strings.TrimSpace(c.DefaultQuery("format", "json")))
	if format != string(auditExportFormatJSON) && format != string(auditExportFormatText) && format != string(auditExportFormatTxt) {
		h.WriteError(c, apperr.New(http.StatusBadRequest, identitycodes.AuditFormatInvalid, "format must be json or text", nil))
		return
	}
	if format == string(auditExportFormatTxt) {
		format = "text"
	}
	f, ok := h.parseAuditListFilter(c)
	if !ok {
		return
	}
	items, err := svc.ListAllMatching(f, 5000)
	if err != nil {
		h.WriteError(c, err)
		return
	}

	filename := fmt.Sprintf("installation-audit.%s", map[string]string{"json": "json", "text": "txt"}[format])
	var body []byte
	var contentType string
	if format == string(auditExportFormatJSON) {
		raw, err := json.MarshalIndent(items, "", "  ")
		if err != nil {
			_ = c.Error(err)
			h.WriteError(c, apperr.New(http.StatusInternalServerError, identitycodes.AuditExportFailed, "export marshal failed", nil))
			return
		}
		body = raw
		contentType = "application/json; charset=utf-8"
	} else {
		body = []byte(formatAuditText(items))
		contentType = "text/plain; charset=utf-8"
	}

	// Meta-audit only after export bytes are successfully generated.
	actor := h.Actor(c)
	filterSummary := map[string]any{
		"time":       c.DefaultQuery("time", "24h"),
		"actor":      f.Actor,
		"callerKind": f.CallerKind,
		"action":     f.Action,
		"resource":   f.Resource,
		"sessionId":  f.SessionID,
		"search":     f.Search,
		"from":       f.From,
		"to":         f.To,
	}
	svc.Record(auditapi.Record{
		Actor:        actor,
		Action:       auditapi.AuditActionAuditExport,
		ResourceType: "audit",
		ResourceID:   "export",
		Outcome:      string(auditapi.AuditOutcomeOK),
		Summary:      fmt.Sprintf("export %s · %d events", format, len(items)),
		Payload: map[string]any{
			"format":  format,
			"filters": filterSummary,
			"count":   len(items),
		},
	})

	c.Header("Content-Disposition", "attachment; filename=\""+filename+"\"")
	c.Data(http.StatusOK, contentType, body)
}
