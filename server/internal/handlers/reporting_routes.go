package handlers

import (
	"github.com/cocofhu/grasp/internal/models"
	reportinghttp "github.com/cocofhu/grasp/internal/reporting/httpapi"
)

// ReportingRouteConfig wires the reporting readers and the HTTP admin policy.
func (h *Handlers) ReportingRouteConfig() reportinghttp.Config {
	return reportinghttp.Config{
		Stats:                  func() reportinghttp.TokenStats { return h.Reporting },
		Dashboard:              func() reportinghttp.Dashboard { return h.Dash },
		WorkingWaitingRunCount: h.workingWaitingRunCount,
		RequireAdmin:           h.requireAdmin,
		WriteError:             writeError,
		WriteErrorStatus:       writeErrorStatus,
		WriteCodedError:        writeCodedError,
		WorkspaceUnavailable:   errWorkspaceUnavailable,
		InvalidBody:            errInvalidRequestBody,
	}
}

// workingWaitingRunCount counts waiting_human runs whose current node is not
// actually waiting: a manual session with a turn running (busy), or a
// successor visit that already started before the run status caught up. The
// board and sidebar list these as executing, so the status bar counts them too.
func (h *Handlers) workingWaitingRunCount() int64 {
	if h.Runs == nil {
		return 0
	}
	var n int64
	for _, cn := range h.runCurrentNodes(h.Runs.List([]models.RunStatus{models.RunStatusWaitingHuman}, "")) {
		if cn.State != models.NodeStateWaitingHuman {
			n++
		}
	}
	return n
}
