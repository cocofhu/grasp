package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestM4SandboxDoctorContract(t *testing.T) {
	const (
		basePath = "/_internal/doctor/sandboxes"
		token    = "sandbox-doctor-contract-fixture"
		local    = "127.0.0.1:43210"
	)
	t.Setenv("GRASP_DOCTOR_TOKEN", token)
	hn := newHarness(t)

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
	hn.h.Sbx = nil
	contract.record("create_unavailable", request(http.MethodPost, basePath, local, token), http.StatusServiceUnavailable)
	contract.record("delete_unavailable", request(http.MethodDelete, destroy, local, token), http.StatusServiceUnavailable)
	contract.assertGolden("sandbox_m4_doctor_contract.json")
}
