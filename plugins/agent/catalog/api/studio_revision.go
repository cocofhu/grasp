package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

var ErrStudioConflict = errors.New("agent changed since it was opened")

// StudioRevision identifies the editable content, independent of a rename.
// Encode files individually to avoid allocating a second full workspace.
func StudioRevision(a Agent) string {
	files := a.Files
	a.Name, a.Files = "", nil
	h := sha256.New()
	enc := json.NewEncoder(h)
	// The catalog DTOs contain only JSON data and the hash writer never fails.
	_ = enc.Encode(a)
	for _, file := range files {
		_ = enc.Encode(file)
	}
	return hex.EncodeToString(h.Sum(nil))
}
