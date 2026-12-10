package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
)

func TestAgentZIPUploadBudget(t *testing.T) {
	hn := newHarness(t)
	req := httptest.NewRequest(http.MethodPost, "/api/agents/import", limitedZIPRequest{})
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	req.Header.Set("Content-Type", "multipart/form-data; boundary=test-agent-limit")
	res := httptest.NewRecorder()
	hn.r.ServeHTTP(res, req)
	var body struct{ Code apperr.Code }
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if res.Code != http.StatusRequestEntityTooLarge || body.Code != apperr.AgentZIPBudgetExceeded {
		t.Fatalf("import returned %d %q, want %d %q", res.Code, body.Code, http.StatusRequestEntityTooLarge, apperr.AgentZIPBudgetExceeded)
	}
}

type limitedZIPRequest struct{}

func (limitedZIPRequest) Read([]byte) (int, error) {
	return 0, &http.MaxBytesError{Limit: 1}
}
