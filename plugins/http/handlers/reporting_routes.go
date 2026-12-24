package handlers

import (
	reportinghttp "github.com/cocofhu/grasp/plugins/conversation/reporting/httpapi"
)

// ReportingRouteConfig wires the reporting readers and the HTTP admin policy.
func (h *Handlers) ReportingRouteConfig() reportinghttp.Config {
	return reportinghttp.Config{
		Stats:                   func() reportinghttp.TokenStats { return h.Reporting },
		Dashboard:               func() reportinghttp.Dashboard { return h.Dash },
		RequireAdmin:            h.requireAdmin,
		WriteError:              writeError,
		WriteErrorStatus:        writeErrorStatus,
		WriteCodedError:         writeCodedError,
		InstallationUnavailable: errInstallationUnavailable,
		InvalidBody:             errInvalidRequestBody,
	}
}
