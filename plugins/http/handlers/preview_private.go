package handlers

import (
	"net/http"
	"strings"

	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
)

// privatePreviewBound rejects a registration once the chat moves to another sandbox.
func (h *Handlers) privatePreviewBound(reg previewtypes.PreviewPort) bool {
	if h.Preview == nil || reg.SandboxName == "" {
		return false
	}
	name, ok := h.Preview.SandboxForSession(reg.SessionID)
	return ok && name == reg.SandboxName
}

// stripPrivateReservedHeaders keeps provider routing credentials out of both
// directions of a private endpoint proxy.
func stripPrivateReservedHeaders(header http.Header) {
	for key := range header {
		lower := strings.ToLower(key)
		if strings.HasPrefix(lower, "e2b-") || strings.HasPrefix(lower, "x-e2b-") || lower == "proxy-authorization" {
			header.Del(key)
		}
	}
}
