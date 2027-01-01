package apperr

import (
	"crypto/sha256"
	"encoding/hex"
)

// DiagnosticRef returns a non-routable reference for opaque, high-entropy
// identifiers. Never use it for passwords, usernames or low-entropy secrets.
func DiagnosticRef(id string) string {
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("grasp/diagnostic/" + id))
	return hex.EncodeToString(sum[:12])
}
