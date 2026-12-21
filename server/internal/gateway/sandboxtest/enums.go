package sandboxtest

// sandboxRoute selects a fake sandbox gateway endpoint.
//
//grasp:enum
type sandboxRoute string

const (
	routeStatus      sandboxRoute = "status"
	routeStart       sandboxRoute = "start"
	routeStop        sandboxRoute = "stop"
	routePrepareStop sandboxRoute = "prepare-stop"
	routeConfirmStop sandboxRoute = "confirm-stop"
	routeLogs        sandboxRoute = "logs"
)
