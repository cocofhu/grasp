package handlers

import "net/http"

// PageHarnessScript is read by the optional platform route.
func (h *Handlers) PageHarnessScript() []byte {
	if h.PageHarness == nil {
		return nil
	}
	return h.PageHarness.Script
}

func (h *Handlers) previewRewriter(prefix string) func(*http.Response) error {
	head := previewStorageShim
	if h.PageHarness != nil {
		head += h.PageHarness.Head(h.WebEnabled)
	}
	return rewritePreviewResponse(prefix, head)
}
