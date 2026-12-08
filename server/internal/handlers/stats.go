package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/reporting"
	"github.com/gin-gonic/gin"
)

var errWorkspaceUnavailable = apperr.New(http.StatusInternalServerError, apperr.WorkspaceUnavailable, "workspace unavailable", nil)

// parseGlobalTokenStatsQuery reads the shared /stats/token filter params.
// Query: window=24h|7d|30d|90d|all (default all), from/to=YYYY-MM-DD (custom
// range, overrides window), granularity=hour|day|week, timezone,
// utcOffsetMinutes, source=all|workflow|solo, status=ok|failed|cancelled,
// phase=production|interactive|chat, modelKey, workflowId, nodeType, runId.
func parseGlobalTokenStatsQuery(c *gin.Context) (reporting.GlobalTokenStatsQuery, bool) {
	return parseTokenStatsQuery(c, reporting.TokenStatsWindowAll)
}

// parseTokenStatsQuery reads the shared stats filters. defaultWindow is used
// only when the request omits window.
func parseTokenStatsQuery(c *gin.Context, defaultWindow reporting.TokenStatsWindow) (reporting.GlobalTokenStatsQuery, bool) {
	if strings.TrimSpace(string(defaultWindow)) == "" {
		defaultWindow = reporting.TokenStatsWindowAll
	}
	q := reporting.GlobalTokenStatsQuery{
		Window:      reporting.TokenStatsWindow(c.DefaultQuery("window", string(defaultWindow))),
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
			writeError(c, apperr.New(http.StatusBadRequest, apperr.UTCOffsetInvalid, "invalid utcOffsetMinutes", nil))
			return q, false
		}
		q.UTCOffsetMinutes = &mins
	}
	return q, true
}

func writeTokenStatsError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, reporting.ErrInvalidTokenStatsWindow),
		errors.Is(err, reporting.ErrInvalidTokenStatsTimezone),
		errors.Is(err, reporting.ErrInvalidTokenStatsRange):
		writeErrorStatus(c, http.StatusBadRequest, err)
	case errors.Is(err, reporting.ErrTokenStatsTimeout):
		writeCodedError(c, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.TokenStatsTimeout, err.Error(), nil), gin.H{"retryable": true})
	default:
		writeError(c, err)
	}
}

// GetGlobalTokenStats returns workspace-wide token analytics for /stats.
func (h *Handlers) GetGlobalTokenStats(c *gin.Context) {
	if h.Reporting == nil {
		writeError(c, errWorkspaceUnavailable)
		return
	}
	q, ok := parseGlobalTokenStatsQuery(c)
	if !ok {
		return
	}
	result, err := h.Reporting.GlobalTokenStats(c.Request.Context(), q)
	if err != nil {
		writeTokenStatsError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// ListTokenUsageEvents pages raw ledger rows (drill-down detail) under the
// same filters as GetGlobalTokenStats. Extra query: page, pageSize, sort.
func (h *Handlers) ListTokenUsageEvents(c *gin.Context) {
	if h.Reporting == nil {
		writeError(c, errWorkspaceUnavailable)
		return
	}
	q, ok := parseGlobalTokenStatsQuery(c)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("pageSize", "50"))
	query := reporting.TokenUsageEventsQuery{GlobalTokenStatsQuery: q, Page: page, PageSize: size}
	query.SetSort(c.Query("sort"))
	result, err := h.Reporting.TokenUsageEvents(c.Request.Context(), query)
	if err != nil {
		writeTokenStatsError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// GetTokenPricing returns the model price table used for cost estimation.
func (h *Handlers) GetTokenPricing(c *gin.Context) {
	if h.Reporting == nil {
		writeError(c, errWorkspaceUnavailable)
		return
	}
	c.JSON(http.StatusOK, h.Reporting.TokenPricing())
}

// UpdateTokenPricing replaces the model price table (admin only).
func (h *Handlers) UpdateTokenPricing(c *gin.Context) {
	if h.Reporting == nil {
		writeError(c, errWorkspaceUnavailable)
		return
	}
	if !h.requireAdmin(c) {
		return
	}
	var body reporting.TokenPricing
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	out, err := h.Reporting.SaveTokenPricing(body)
	if err != nil {
		if errors.Is(err, reporting.ErrInvalidTokenPricing) {
			writeErrorStatus(c, http.StatusBadRequest, err)
			return
		}
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}
