package handlers_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

func TestM4SandboxDoctorContract(t *testing.T) {
	const (
		basePath = "/_internal/doctor/sandboxes"
		token    = "sandbox-doctor-contract-fixture"
		local    = "127.0.0.1:43210"
	)
	t.Setenv("GRASP_DOCTOR_TOKEN", token)
	hn := newHarness(t)
	bridge, port := sandboxtest.ACPServer(t)
	defer bridge.Close()
	hn.fg.ACPPort = port

	request := func(method, path, remote, bearer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = remote
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		w := httptest.NewRecorder()
		hn.r.ServeHTTP(w, req)
		return w
	}
	contract := newM4HTTPContract(t, hn)
	contract.record("create_auth_required", request(http.MethodPost, basePath, local, ""), http.StatusUnauthorized)
	contract.record("create_non_loopback", request(http.MethodPost, basePath, "192.0.2.40:43210", token), http.StatusUnauthorized)
	hn.fg.FailCreate = true
	contract.record("create_gateway_failure", request(http.MethodPost, basePath, local, token), http.StatusBadGateway)
	hn.fg.FailCreate = false
	created := contract.record("create_local", request(http.MethodPost, basePath, local, token), http.StatusCreated)
	fields, ok := created.(map[string]any)
	if !ok {
		t.Fatalf("created diagnostic response = %#v", created)
	}
	id, ok := fields["id"].(string)
	if !ok || strings.TrimSpace(id) == "" {
		t.Fatalf("created diagnostic id = %#v", fields["id"])
	}
	records := sandboxrecords.NewRecords(hn.db)
	row, err := records.ByName(id)
	if err != nil || !row.HasProject() || hn.fg.LastCreateEnv()["GRASP_PROJECT_RUNTIME"] != "1" {
		t.Fatalf("expected a project-backed diagnostic guest, got %v", err)
	}
	destroy := basePath + "/" + id
	contract.record("delete_wrong_token", request(http.MethodDelete, destroy, local, "wrong-contract-fixture"), http.StatusUnauthorized)
	hn.fg.FailDelete = true
	contract.record("delete_gateway_failure", request(http.MethodDelete, destroy, local, token), http.StatusBadGateway)
	hn.fg.FailDelete = false
	if w := request(http.MethodDelete, destroy, local, token); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Fatalf("diagnostic deletion = %d, %q", w.Code, w.Body.String())
	}
	if w := request(http.MethodDelete, destroy, local, token); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Fatalf("repeated diagnostic deletion = %d, %q", w.Code, w.Body.String())
	}
	if _, err := records.Get(row.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("diagnostic reservation survived deletion: %v", err)
	}
	user, err := hn.sandboxService().ProjectSandbox(t.Context(), "admin", "user-project", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := hn.sandboxService().WaitReady(t.Context(), user.ID, nil); err != nil {
		t.Fatal(err)
	}
	other, err := records.Get(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if w := request(http.MethodDelete, basePath+"/"+other.Name, local, token); w.Code != http.StatusBadGateway {
		t.Fatalf("diagnostic deletion of a user project returned %d", w.Code)
	}
	if _, err := records.Get(user.ID); err != nil {
		t.Fatalf("diagnostic deletion affected the user project: %v", err)
	}
	hn.h.Sbx = nil
	contract.record("create_unavailable", request(http.MethodPost, basePath, local, token), http.StatusServiceUnavailable)
	contract.record("delete_unavailable", request(http.MethodDelete, destroy, local, token), http.StatusServiceUnavailable)
	contract.assertGolden("sandbox_m4_doctor_contract.json")
}
