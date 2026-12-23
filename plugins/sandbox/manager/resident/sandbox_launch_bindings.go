package resident

import (
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

func gitBindingsFingerprint(credentials []hostingapi.GitCredential) string {
	return gateway.SpecFingerprint(gateway.Spec{GitCredentials: credentials})
}
