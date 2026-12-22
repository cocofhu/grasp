package resident

import (
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

func gitBindingsFingerprint(credentials []hostingapi.GitCredential) string {
	return gateway.SpecFingerprint(gateway.Spec{GitCredentials: credentials})
}
