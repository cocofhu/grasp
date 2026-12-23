package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	"github.com/cocofhu/grasp/plugins/conversation/reporting"
)

// platformStatus returns the shell StatusMetrics (Auth-protected via /api group).
// Query: timezone=IANA (preferred), utcOffsetMinutes=int (fallback, east of UTC positive).
func (h *handlers) platformStatus(c *gin.Context) {
	svc := h.Dashboard()
	if svc == nil {
		h.WriteError(c, apperr.New(http.StatusInternalServerError, conversationcodes.DashboardUnavailable, "dashboard unavailable", nil))
		return
	}
	q := reporting.PlatformStatusQuery{
		Timezone: c.Query("timezone"),
	}
	if raw := strings.TrimSpace(c.Query("utcOffsetMinutes")); raw != "" {
		mins, err := strconv.Atoi(raw)
		if err != nil {
			h.WriteError(c, apperr.New(http.StatusBadRequest, conversationcodes.UTCOffsetInvalid, "invalid utcOffsetMinutes", nil))
			return
		}
		q.UTCOffsetMinutes = &mins
	}
	st, err := svc.PlatformStatus(c.Request.Context(), q)
	if err != nil {
		if errors.Is(err, reporting.ErrInvalidTokenStatsTimezone) {
			h.WriteErrorStatus(c, http.StatusBadRequest, err)
			return
		}
		h.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, st)
}
