package routes

import (
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	"github.com/cocofhu/grasp/plugins/conversation/api/statstime"
	statusapi "github.com/cocofhu/grasp/plugins/conversation/platformstatus/api"
)

func platformStatus(reader statusapi.Reader, writeError func(*gin.Context, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		if reader == nil {
			writeError(c, apperr.New(http.StatusInternalServerError, conversationcodes.DashboardUnavailable, "dashboard unavailable", nil))
			return
		}
		offset, err := statstime.ParseOffset(c.Query("utcOffsetMinutes"))
		if err != nil {
			writeError(c, err)
			return
		}
		st, err := reader.PlatformStatus(c.Request.Context(), statusapi.Query{
			Timezone: c.Query("timezone"), UTCOffsetMinutes: offset,
		})
		if err != nil {
			writeError(c, err)
			return
		}
		c.JSON(http.StatusOK, st)
	}
}
