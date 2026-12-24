package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
)

func TestWriteInstallationErrBranches(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		err  error
		code int
	}{
		{installationapi.ErrEmptyInstallationName, http.StatusBadRequest},
		{installationapi.ErrSecretPlaceholderOnNewKey, http.StatusBadRequest},
		{installationapi.ErrSecretPlaceholderOnPublicValue, http.StatusBadRequest},
		{installationapi.ErrUnknownModelDisplayNameTooLong, http.StatusBadRequest},
		{installationapi.ErrInstallationMissing, http.StatusNotFound},
		{errors.New("boom"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		writeInstallationErr(c, tc.err)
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
			agentcodes.AliasTaken, credentialapi.ErrCredentialAliasTaken.Error(), "example"},
		{"missing secrets key", crypto.ErrNoSecretsKey, http.StatusPreconditionFailed,
			agentcodes.SecretsKeyMissing, "server secrets key is missing or invalid", nil},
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
			if w.Code != tc.status || body.Code != tc.code || body.Message != tc.message ||
				body.Alias != nil || body.Params["alias"] != tc.alias {
				t.Fatalf("credential response: %d %s", w.Code, w.Body)
			}
		})
	}
}
