package resident

import (
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/gateway"
)

func gitBindingsFingerprint(credentials []hostingapi.GitCredential) string {
	return gateway.SpecFingerprint(gateway.Spec{GitCredentials: credentials})
}
