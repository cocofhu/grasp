package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
)

type recordingSSHKeys struct {
	api.SSHKeys
	username string
	name     string
	line     string
	id       uint
	err      error
}

func (s *recordingSSHKeys) List(_ context.Context, username string) ([]api.SSHKey, error) {
	s.username = username
	return []api.SSHKey{{ID: 17, Name: "work"}}, s.err
}

func (s *recordingSSHKeys) Add(_ context.Context, username, name, line string) (api.SSHKey, error) {
	s.username, s.name, s.line = username, name, line
	return api.SSHKey{ID: 18, Name: name, PublicKey: line}, s.err
}

func (s *recordingSSHKeys) Delete(_ context.Context, username string, id uint) error {
	s.username, s.id = username, id
	return s.err
}

type keyRequestCase struct {
	name, method, path, body string
	status                   int
	response                 string
}

func TestSSHKeyHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const body = `{"name":"travel","publicKey":"ssh-ed25519 sample","username":"mallory"}`
	tests := []keyRequestCase{
		{"list", http.MethodGet, "/keys", "", 200, `"keys":[{"id":17,`},
		{"add", http.MethodPost, "/keys", body, 201, `"id":18,"name":"travel","publicKey":"ssh-ed25519 sample"`},
		{"delete", http.MethodDelete, "/keys/17", "", 200, `"status":"ok"`},
		{"malformed request", http.MethodPost, "/keys", "{", 400, string(apperr.InvalidRequestBody)},
		{"negative id", http.MethodDelete, "/keys/-1", "", 400, string(identitycodes.SSHKeyIDInvalid)},
		{"overflow id", http.MethodDelete, "/keys/4294967296", "", 400, string(identitycodes.SSHKeyIDInvalid)},
	}
	for _, tc := range tests {
		for _, mode := range []string{"online", "unauthenticated", "disabled", "failure"} {
			if tc.status >= 400 && mode != "online" {
				continue
			}
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				tc.check(t, mode)
			})
		}
	}
}

func (tc keyRequestCase) check(t *testing.T, mode string) {
	t.Helper()
	svc := &recordingSSHKeys{}
	h := KeyHandlers{
		SSHKeys: svc,
		Username: func(c *gin.Context) (string, bool) {
			if mode == "unauthenticated" {
				c.AbortWithStatus(http.StatusUnauthorized)
				return "", false
			}
			return "alice", true
		},
		WriteError: func(c *gin.Context, err error) {
			appErr, ok := err.(*apperr.Error)
			if !ok {
				t.Fatalf("unexpected key error %v", err)
			}
			c.JSON(appErr.Status, gin.H{"code": appErr.Code})
		},
		InvalidRequestBody: apperr.New(400, apperr.InvalidRequestBody, "bad body", nil),
	}
	status, response := tc.status, tc.response
	switch mode {
	case "unauthenticated":
		status, response = 401, ""
	case "disabled":
		h.SSHKeys = nil
		status, response = 503, string(identitycodes.SSHKeysUnavailable)
	case "failure":
		svc.err = apperr.New(503, identitycodes.SSHKeysUnavailable, "store offline", nil)
		status, response = 503, string(identitycodes.SSHKeysUnavailable)
	}
	router := gin.New()
	router.GET("/keys", h.ListSSHKeys)
	router.POST("/keys", h.AddSSHKey)
	router.DELETE("/keys/:id", h.DeleteSSHKey)
	out := httptest.NewRecorder()
	router.ServeHTTP(out, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
	if out.Code != status || !strings.Contains(out.Body.String(), response) {
		t.Fatalf("got %d %s, want %d containing %q", out.Code, out.Body.String(), status, response)
	}
	svc.verify(t, tc.method, status >= 400 && mode != "failure")
}

func (s *recordingSSHKeys) verify(t *testing.T, method string, rejected bool) {
	t.Helper()
	if rejected {
		if s.username != "" {
			t.Fatalf("rejected request reached store as %q", s.username)
		}
		return
	}
	if s.username != "alice" {
		t.Fatalf("key owner %q", s.username)
	}
	if method == http.MethodPost && (s.name != "travel" || s.line != "ssh-ed25519 sample") {
		t.Fatalf("incorrect add request: %+v", s)
	}
	if method == http.MethodDelete && s.id != 17 {
		t.Fatalf("deleted key %d", s.id)
	}
}
