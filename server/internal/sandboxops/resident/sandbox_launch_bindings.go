package resident

import (
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func gitBindingsFingerprint(credentials []sandbox.GitCredential) string {
	return sandbox.SpecFingerprint(sandbox.Spec{GitCredentials: credentials})
}
