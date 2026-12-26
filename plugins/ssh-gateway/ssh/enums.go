package sshgateway

// sessionRequest identifies SSH requests that start an interactive channel program.
//
//grasp:enum
type sessionRequest string

const (
	requestShell     sessionRequest = "shell"
	requestExec      sessionRequest = "exec"
	requestSubsystem sessionRequest = "subsystem"
)
