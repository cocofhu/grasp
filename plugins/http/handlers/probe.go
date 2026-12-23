package handlers

// ServerProbeStatus appears in server readiness and liveness responses.
//
//grasp:enum
type ServerProbeStatus string

const (
	ServerProbeStatusReady         ServerProbeStatus = "ok"
	ServerProbeStatusAlive         ServerProbeStatus = "alive"
	ServerProbeStatusDatabaseError ServerProbeStatus = "db_error"
	ServerProbeStatusShuttingDown  ServerProbeStatus = "shutting_down"
)
