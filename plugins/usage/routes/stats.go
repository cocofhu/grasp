package routes

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/usage/api/pricing"
	"github.com/cocofhu/grasp/plugins/usage/api/stats"
	"github.com/cocofhu/grasp/plugins/usage/api/statstime"
)

// parseGlobalTokenStatsQuery reads the shared /stats/token filter params.
// Query: window=24h|7d|30d|90d|all (default all), from/to=YYYY-MM-DD (custom
// range, overrides window), granularity=hour|day|week, timezone,
// utcOffsetMinutes, source=all|conversation, status=ok|failed|cancelled,
// phase=chat, modelKey, sessionId.
func (h *handlers) parseGlobalTokenStatsQuery(c *gin.Context) (stats.GlobalTokenStatsQuery, bool) {
	q := stats.GlobalTokenStatsQuery{
		Window:      stats.TokenStatsWindow(c.DefaultQuery("window", string(stats.TokenStatsWindowAll))),
		From:        strings.TrimSpace(c.Query("from")),
		To:          strings.TrimSpace(c.Query("to")),
		Granularity: stats.TokenStatsBucket(strings.TrimSpace(c.Query("granularity"))),
		Timezone:    c.Query("timezone"),
		Source:      stats.GlobalTokenStatsSource(c.DefaultQuery("source", string(stats.GlobalTokenStatsSourceAll))),
		Status:      strings.TrimSpace(c.Query("status")),
		Phase:       strings.TrimSpace(c.Query("phase")),
		ModelKey:    strings.TrimSpace(c.Query("modelKey")),
		SessionID:   strings.TrimSpace(c.Query("sessionId")),
	}
	offset, err := statstime.ParseOffset(c.Query("utcOffsetMinutes"))
	if err != nil {
		h.WriteStatsError(c, err)
		return q, false
	}
	q.UTCOffsetMinutes = offset
	return q, true
}

// globalTokenStats returns installation-wide token analytics for /stats.
func (h *handlers) globalTokenStats(c *gin.Context) {
	q, ok := h.parseGlobalTokenStatsQuery(c)
	if !ok {
		return
	}
	result, err := h.GlobalTokenStats(c.Request.Context(), q)
	if err != nil {
		h.WriteStatsError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// tokenUsageEvents pages raw ledger rows (drill-down detail) under the
// same filters as globalTokenStats. Extra query: page, pageSize, sort.
func (h *handlers) tokenUsageEvents(c *gin.Context) {
	q, ok := h.parseGlobalTokenStatsQuery(c)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("pageSize", "50"))
	query := stats.TokenUsageEventsQuery{
		GlobalTokenStatsQuery: q, Page: page, PageSize: size, Sort: stats.TokenUsageOrder(c.Query("sort")),
	}
	result, err := h.TokenUsageEvents(c.Request.Context(), query)
	if err != nil {
		h.WriteStatsError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// tokenPricing returns the model price table used for cost estimation.
func (h *handlers) tokenPricing(c *gin.Context) {
	c.JSON(http.StatusOK, pricing.Load(h.Pricing))
}

// updateTokenPricing replaces the model price table (admin only).
func (h *handlers) updateTokenPricing(c *gin.Context) {
	if !h.RequireAdmin(c) {
		return
	}
	var body pricing.Table
	if err := c.ShouldBindJSON(&body); err != nil {
		h.WriteStatsError(c, apperr.New(http.StatusBadRequest, apperr.InvalidRequestBody, "invalid request body", nil))
		return
	}
	out, err := pricing.Save(h.Pricing, body)
	if err != nil {
		h.WriteStatsError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}
