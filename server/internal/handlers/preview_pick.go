package handlers

import (
	_ "embed"
	"net/http"

	"github.com/gin-gonic/gin"
)

//go:embed preview-pick.js
var previewPickJS []byte

// PreviewPickScript serves the cooperative pick.js for registered app previews.
// The script runs in the app origin (loaded via <script src>) and postMessages
// selector / URL back to the Grasp parent. No auth: it is public static JS.
func (h *Handlers) PreviewPickScript(c *gin.Context) {
	c.Header("Cache-Control", "public, max-age=300")
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Cross-Origin-Resource-Policy", "cross-origin")
	c.Data(http.StatusOK, "application/javascript; charset=utf-8", previewPickJS)
}

// PageHarness contributes trusted markup to proxied preview documents. It
// executes at the HTTP edge, outside the resource pool and the project.
type PageHarness func() string

func PreviewPicker() string { return `<script defer src="/preview-pick.js"></script>` }

func (h *Handlers) previewRewriter(prefix string) func(*http.Response) error {
	head := previewStorageShim
	if h.PageHarness != nil {
		head += h.PageHarness()
	}
	return rewritePreviewResponse(prefix, head)
}
