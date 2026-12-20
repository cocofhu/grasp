package resident

import (
	"github.com/cocofhu/grasp/internal/gateway"
)

func gitBindingsFingerprint(credentials []gateway.GitCredential) string {
	return gateway.SpecFingerprint(gateway.Spec{GitCredentials: credentials})
}
