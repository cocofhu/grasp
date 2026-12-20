package api

import "errors"

// ErrConversationSandboxGone identifies a missing workload with no saved file recovery.
var ErrConversationSandboxGone = errors.New("conversation sandbox no longer exists")

// ResidentEndpoint describes the addresses to record after a successful resume.
type ResidentEndpoint struct {
	Host           string
	ACPPort        int
	CodeServerPort int
}
