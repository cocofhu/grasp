package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

func TestUncodedErrorsRenderInTheReadersLanguage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	err := prompts.NewError(prompts.RunFailureDefaultReason, nil)
	for header, want := range map[string]lang.Tag{"en-US,en;q=0.9": lang.EN, "": lang.ZH, "zh-CN": lang.ZH} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		c.Request.Header.Set("Accept-Language", header)
		writeErrorStatus(c, http.StatusBadRequest, err)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), prompts.Text(want, prompts.RunFailureDefaultReason, nil)) {
			t.Errorf("Accept-Language %q: %d %s", header, w.Code, w.Body)
		}
	}
}
