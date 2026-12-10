package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/reporting"
	"github.com/gin-gonic/gin"
)

// parseGlobalTokenStatsQuery reads the shared /stats/token filter params.
// Query: window=24h|7d|30d|90d|all (default all), from/to=YYYY-MM-DD (custom
// range, overrides window), granularity=hour|day|week, timezone,
// utcOffsetMinutes, source=all|workflow|solo, status=ok|failed|cancelled,
// phase=production|interactive|chat, modelKey, workflowId, nodeType, runId.
func (h *handlers) parseGlobalTokenStatsQuery(c *gin.Context) (reporting.GlobalTokenStatsQuery, bool) {
	q := reporting.GlobalTokenStatsQuery{
		Window:      reporting.TokenStatsWindow(c.DefaultQuery("window", string(reporting.TokenStatsWindowAll))),
		From:        strings.TrimSpace(c.Query("from")),
		To:          strings.TrimSpace(c.Query("to")),
		Granularity: reporting.TokenStatsBucket(strings.TrimSpace(c.Query("granularity"))),
		Timezone:    c.Query("timezone"),
		Source:      reporting.GlobalTokenStatsSource(c.DefaultQuery("source", string(reporting.GlobalTokenStatsSourceAll))),
		Status:      strings.TrimSpace(c.Query("status")),
		Phase:       strings.TrimSpace(c.Query("phase")),
		ModelKey:    strings.TrimSpace(c.Query("modelKey")),
		WorkflowID:  strings.TrimSpace(c.Query("workflowId")),
		NodeType:    strings.TrimSpace(c.Query("nodeType")),
		RunID:       strings.TrimSpace(c.Query("runId")),
	}
	if raw := strings.TrimSpace(c.Query("utcOffsetMinutes")); raw != "" {
		mins, err := strconv.Atoi(raw)
		if err != nil {
			h.WriteError(c, apperr.New(http.StatusBadRequest, apperr.UTCOffsetInvalid, "invalid utcOffsetMinutes", nil))
			return q, false
		}
		q.UTCOffsetMinutes = &mins
	}
	return q, true
}

func (h *handlers) writeTokenStatsError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, reporting.ErrInvalidTokenStatsWindow),
		errors.Is(err, reporting.ErrInvalidTokenStatsTimezone),
		errors.Is(err, reporting.ErrInvalidTokenStatsRange):
		h.WriteErrorStatus(c, http.StatusBadRequest, err)
	case errors.Is(err, reporting.ErrTokenStatsTimeout):
		h.WriteCodedError(c, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.TokenStatsTimeout, err.Error(), nil), gin.H{"retryable": true})
	default:
		h.WriteError(c, err)
	}
}

// globalTokenStats returns workspace-wide token analytics for /stats.
func (h *handlers) globalTokenStats(c *gin.Context) {
	svc := h.Stats()
	if svc == nil {
		h.WriteError(c, h.WorkspaceUnavailable)
		return
	}
	q, ok := h.parseGlobalTokenStatsQuery(c)
	if !ok {
		return
	}
	result, err := svc.GlobalTokenStats(c.Request.Context(), q)
	if err != nil {
		h.writeTokenStatsError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// tokenUsageEvents pages raw ledger rows (drill-down detail) under the
// same filters as globalTokenStats. Extra query: page, pageSize, sort.
func (h *handlers) tokenUsageEvents(c *gin.Context) {
	svc := h.Stats()
	if svc == nil {
		h.WriteError(c, h.WorkspaceUnavailable)
		return
	}
	q, ok := h.parseGlobalTokenStatsQuery(c)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("pageSize", "50"))
	query := reporting.TokenUsageEventsQuery{GlobalTokenStatsQuery: q, Page: page, PageSize: size}
	query.SetSort(c.Query("sort"))
	result, err := svc.TokenUsageEvents(c.Request.Context(), query)
	if err != nil {
		h.writeTokenStatsError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// tokenPricing returns the model price table used for cost estimation.
func (h *handlers) tokenPricing(c *gin.Context) {
	svc := h.Stats()
	if svc == nil {
		h.WriteError(c, h.WorkspaceUnavailable)
		return
	}
	c.JSON(http.StatusOK, svc.TokenPricing())
}

// updateTokenPricing replaces the model price table (admin only).
func (h *handlers) updateTokenPricing(c *gin.Context) {
	svc := h.Stats()
	if svc == nil {
		h.WriteError(c, h.WorkspaceUnavailable)
		return
	}
	if !h.RequireAdmin(c) {
		return
	}
	var body reporting.TokenPricing
	if err := c.ShouldBindJSON(&body); err != nil {
		h.WriteError(c, h.InvalidBody)
		return
	}
	out, err := svc.SaveTokenPricing(body)
	if err != nil {
		if errors.Is(err, reporting.ErrInvalidTokenPricing) {
			h.WriteErrorStatus(c, http.StatusBadRequest, err)
			return
		}
		h.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}
