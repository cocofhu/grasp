package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/crypto"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"

	"github.com/gin-gonic/gin"
)

func TestWriteWorkspaceErrBranches(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		err  error
		code int
	}{
		{workspaceapi.ErrEmptyWorkspaceName, http.StatusBadRequest},
		{workspaceapi.ErrSecretPlaceholderOnNewKey, http.StatusBadRequest},
		{workspaceapi.ErrSecretPlaceholderOnPublicValue, http.StatusBadRequest},
		{workspaceapi.ErrUnknownModelDisplayNameTooLong, http.StatusBadRequest},
		{workspaceapi.ErrWorkspaceMissing, http.StatusNotFound},
		{errors.New("boom"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		writeWorkspaceErr(c, tc.err)
		if w.Code != tc.code {
			t.Fatalf("%v: got %d want %d body=%s", tc.err, w.Code, tc.code, w.Body.String())
		}
	}
}

func TestWriteCredentialErrUsesCodedResponse(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		status  int
		code    apperr.Code
		message string
		alias   any
	}{
		{"alias taken", &credentialapi.CredentialAliasTakenError{Alias: "example"}, http.StatusConflict,
			apperr.AliasTaken, credentialapi.ErrCredentialAliasTaken.Error(), "example"},
		{"missing secrets key", crypto.ErrNoSecretsKey, http.StatusPreconditionFailed,
			apperr.SecretsKeyMissing, "server secrets key is missing or invalid", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			writeCredentialErr(c, tc.err)
			var body struct {
				apperr.Response
				Alias *string `json:"alias"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != tc.status || body.Code != tc.code || body.Message != tc.message || body.Error != tc.message ||
				body.Alias != nil || body.Params["alias"] != tc.alias {
				t.Fatalf("credential response: %d %s", w.Code, w.Body)
			}
		})
	}
}
