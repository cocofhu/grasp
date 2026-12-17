package handlers_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	runmodule "github.com/cocofhu/grasp/internal/run"

	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/workflow"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/handlers"
	"github.com/cocofhu/grasp/internal/identity"
	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/project"
	"github.com/cocofhu/grasp/internal/router"
	"github.com/cocofhu/grasp/internal/workflow/keyowner"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/ssh"
)

const identityHTTPGolden = "testdata/identity_http_contract.json"

type identityHTTPResponse struct {
	Status  int         `json:"status"`
	Headers http.Header `json:"headers,omitempty"`
	Body    any         `json:"body,omitempty"`
	started time.Time
}

type identityHTTPContract struct {
	t       *testing.T
	router  http.Handler
	samples map[string]*identityHTTPResponse
}

func (c identityHTTPContract) request(name, method, path string, cookie *http.Cookie, body any, status int) *identityHTTPResponse {
	c.t.Helper()
	return c.requestHeaders(name, method, path, cookie, body, status, nil)
}

func (c identityHTTPContract) requestHeaders(name, method, path string, cookie *http.Cookie, body any, status int, headers map[string]string) *identityHTTPResponse {
	c.t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	req.Header.Set("Accept-Language", "en")
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}

	result := httptest.NewRecorder()
	started := time.Now()
	c.router.ServeHTTP(result, req)
	if result.Code != status {
		c.t.Fatalf("%s: %s %s = %d, want %d (%s)", name, method, path, result.Code, status, result.Body)
	}
	snapshot := &identityHTTPResponse{Status: result.Code, Headers: make(http.Header), started: started}
	for _, key := range []string{"Cache-Control", "Content-Type", "Retry-After", "Set-Cookie", "WWW-Authenticate"} {
		for _, value := range result.Header().Values(key) {
			snapshot.Headers.Add(key, value)
		}
	}
	if result.Body.Len() != 0 {
		if err := json.Unmarshal(result.Body.Bytes(), &snapshot.Body); err != nil {
			c.t.Fatalf("%s: invalid JSON: %v", name, err)
		}
	}
	if _, exists := c.samples[name]; exists {
		c.t.Fatalf("duplicate Identity snapshot %q", name)
	}
	c.samples[name] = snapshot
	return snapshot
}

func identityBody(t *testing.T, response any) map[string]any {
	t.Helper()
	body, ok := response.(map[string]any)
	if !ok {
		t.Fatalf("expected Identity JSON object, got %T", response)
	}
	return body
}

func identityArray(t *testing.T, response any) []any {
	t.Helper()
	rows, ok := response.([]any)
	if !ok {
		t.Fatalf("expected explicit Identity JSON array, got %T", response)
	}
	return rows
}

func normalizeIdentityTime(t *testing.T, body map[string]any, field string, minimum, maximum time.Time) {
	t.Helper()
	raw, _ := body[field].(string)
	value, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil || value.Before(minimum.Add(-time.Second)) || value.After(maximum.Add(time.Second)) {
		t.Fatalf("%s = %q outside [%v, %v]: %v", field, raw, minimum, maximum, err)
	}
	body[field] = "<" + field + ">"
}

func normalizeIdentityAccount(t *testing.T, body map[string]any, opened time.Time) {
	t.Helper()
	for _, field := range []string{"created_at", "updated_at"} {
		normalizeIdentityTime(t, body, field, opened, time.Now())
	}
}

func normalizeIdentitySession(t *testing.T, response *identityHTTPResponse, ttl time.Duration) *http.Cookie {
	t.Helper()
	cookies := (&http.Response{Header: response.Headers}).Cookies()
	if len(cookies) != 1 {
		t.Fatalf("session issue set %d cookies, want one", len(cookies))
	}
	cookie := cookies[0]
	raw, err := hex.DecodeString(cookie.Value)
	if err != nil || len(raw) != 32 || cookie.Name != auth.CookieName {
		t.Fatal("issued cookie did not contain a 32-byte session token")
	}
	if cookie.MaxAge < int(ttl.Seconds())-1 || cookie.MaxAge > int(ttl.Seconds()) {
		t.Fatalf("session cookie Max-Age = %d, want %v", cookie.MaxAge, ttl)
	}
	response.Headers["Set-Cookie"][0] = strings.Replace(response.Headers["Set-Cookie"][0], cookie.Value, "<session-token>", 1)
	normalizeIdentityTime(t, identityBody(t, response.Body), "expires_at", response.started.Add(ttl), time.Now().Add(ttl))
	return cookie
}

func TestIdentityHTTPContracts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	cfg := &config.Config{}
	configForRequest := func() *config.Config { return cfg }
	authModule := identity.NewAuth(db, configForRequest)
	workflows := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, workflowtest.NewSessionRemoval(db).RemoveWorkflow)
	httpHandlers := &handlers.Handlers{
		Auth:            auth.NewHTTP(authModule.Ports),
		WF:              workflows,
		WorkflowEdit:    workflows,
		WorkflowHistory: workflows,
		Runs:            runmodule.New(db),
		APIKeys:         identity.NewWorkflowAPIKeys(db, keyowner.New(db).Check),
		SSHKeys:         identity.NewSSHKeys(db, configForRequest),
	}
	contract := identityHTTPContract{t: t, router: router.New(httpHandlers, configForRequest), samples: map[string]*identityHTTPResponse{}}
	opened := time.Now()
	setupPath := "/api/auth/setup"
	accountsPath := "/api/admin/accounts"
	loginPath := "/api/auth/login"
	mePath := "/api/auth/me"
	contract.request("setup_required", http.MethodGet, setupPath, nil, nil, 200)
	contract.request("setup_invalid_code", http.MethodPost, setupPath, nil, map[string]string{"setup_code": "invalid"}, 401)
	code, err := authModule.Ports.Installation.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	issued := contract.request("setup_owner", http.MethodPost, setupPath, nil, map[string]string{
		"setup_code": code, "username": "Owner", "password": "fixture-owner-password", "redirect": "/settings/account",
	}, 201)
	ttl := cfg.Auth.SessionTTLDuration()
	owner := normalizeIdentitySession(t, issued, ttl)
	contract.request("setup_complete", http.MethodGet, setupPath, nil, nil, 200)
	contract.request("setup_cannot_repeat", http.MethodPost, setupPath, nil, map[string]string{}, 409)
	ownerInfo := contract.request("me_owner", http.MethodGet, mePath, owner, nil, 200)
	normalizeIdentityTime(t, identityBody(t, ownerInfo.Body), "expires_at", issued.started.Add(ttl), time.Now().Add(ttl))

	contract.request("accounts_unauthorized", http.MethodGet, accountsPath, nil, nil, 401)
	contract.request("account_last_admin", http.MethodPatch, accountsPath+"/owner", owner, map[string]bool{"disabled": true}, 409)
	memberCreated := contract.request("account_create", http.MethodPost, accountsPath, owner, map[string]string{
		"username": "Member", "password": "fixture-member-password",
	}, 201)
	normalizeIdentityAccount(t, identityBody(t, memberCreated.Body), opened)
	memberUpdated := contract.request("account_update", http.MethodPatch, accountsPath+"/member", owner, map[string]bool{"is_admin": false}, 200)
	normalizeIdentityAccount(t, identityBody(t, memberUpdated.Body), opened)
	accounts := contract.request("account_list", http.MethodGet, accountsPath, owner, nil, 200)
	for _, account := range identityArray(t, accounts.Body) {
		normalizeIdentityAccount(t, identityBody(t, account), opened)
	}
	contract.request("password_reset", http.MethodPut, accountsPath+"/member/password", owner,
		map[string]string{"new_password": "fixture-admin-reset-password"}, 204)
	contract.request("login_invalid", http.MethodPost, loginPath, nil,
		map[string]string{"username": "member", "password": "fixture-incorrect-password"}, 401)
	contract.requestHeaders("login_cross_site", http.MethodPost, loginPath, nil, map[string]string{}, 403,
		map[string]string{"Sec-Fetch-Site": "cross-site"})
	memberIssued := contract.request("login_member_secure_cookie", http.MethodPost, "https://example.com"+loginPath, nil,
		map[string]string{"username": "member", "password": "fixture-admin-reset-password", "redirect": "//other.example/path"}, 200)
	member := normalizeIdentitySession(t, memberIssued, ttl)
	contract.request("accounts_regular_member", http.MethodGet, accountsPath, member, nil, 403)

	runIdentityWorkflowKeyContracts(t, contract, &harness{db: db}, owner)
	runIdentitySSHKeyContracts(t, contract, owner, member)

	contract.request("password_change", http.MethodPut, "/api/auth/password", member,
		map[string]string{"current_password": "fixture-admin-reset-password", "new_password": "fixture-member-new-password"}, 204)
	contract.request("me_after_password_revocation", http.MethodGet, mePath, member, nil, 401)
	contract.request("logout_owner", http.MethodPost, "/api/auth/logout", owner, nil, 200)
	contract.request("me_after_logout", http.MethodGet, mePath, owner, nil, 401)

	// Six prior setup, login and password operations count against the same IP.
	for i := range 4 {
		contract.request("setup_repeat_attempt_"+strconv.Itoa(i+1), http.MethodPost, setupPath, nil, map[string]string{}, 409)
	}
	contract.request("setup_rate_limited", http.MethodPost, setupPath, nil, map[string]string{}, 429)

	golden, err := os.ReadFile(identityHTTPGolden)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]json.RawMessage
	if err := json.Unmarshal(golden, &want); err != nil {
		t.Fatal(err)
	}
	if len(want) != len(contract.samples) {
		t.Fatalf("Identity snapshot count = %d, want %d", len(contract.samples), len(want))
	}
	for name, sample := range contract.samples {
		encoded, err := json.Marshal(sample)
		if err != nil {
			t.Fatal(err)
		}
		requireV1Snapshot(t, want, name, decodeV1Snapshot(t, encoded))
	}
}

func runIdentityWorkflowKeyContracts(t *testing.T, c identityHTTPContract, hn *harness, owner *http.Cookie) {
	t.Helper()
	const workflowID = "wf-identity-contract"
	seedPublishedWorkflow(t, hn, workflowID)
	path := "/api/workflows/" + workflowID + "/api-keys"
	c.request("workflow_key_empty", http.MethodGet, path, owner, nil, 200)
	c.request("workflow_key_name_required", http.MethodPost, path, owner, map[string]string{"name": " "}, 400)
	created := c.request("workflow_key_create", http.MethodPost, path, owner, map[string]string{"name": " Build key "}, 201)
	body := identityBody(t, created.Body)
	token, _ := body["key"].(string)
	id, _ := body["id"].(string)
	if !regexp.MustCompile("^cf_wf_[0-9a-f]{32}$").MatchString(token) ||
		!regexp.MustCompile("^key-[0-9a-f]{8}$").MatchString(id) {
		t.Fatal("unexpected one-time workflow key or ID format")
	}
	prefix := "cf_wf_" + strings.Repeat("•", 16) + token[len(token)-4:]
	if body["key_prefix"] != prefix {
		t.Fatal("workflow key prefix failed to preserve the masked suffix")
	}
	body["id"], body["key"], body["key_prefix"] = "<key-id>", "<one-time-key>", "<masked-key-prefix>"
	normalizeIdentityTime(t, body, "created_at", created.started, time.Now())
	active := c.request("workflow_key_list", http.MethodGet, path, owner, nil, 200)
	rows := identityArray(t, active.Body)
	if len(rows) != 1 {
		t.Fatalf("active workflow keys = %d, want one", len(rows))
	}
	row := identityBody(t, rows[0])
	if row["id"] != id || row["key_prefix"] != prefix {
		t.Fatal("workflow key list lost the created ID or masked prefix")
	}
	row["id"], row["key_prefix"] = "<key-id>", "<masked-key-prefix>"
	normalizeIdentityTime(t, row, "created_at", created.started, time.Now())
	authz := map[string]string{"Authorization": "Bearer " + token}
	c.requestHeaders("workflow_key_authenticates", http.MethodGet, "/v1/runs/missing-identity-test", nil, nil, 404, authz)
	c.request("workflow_key_revoke", http.MethodDelete, path+"/"+id, owner, nil, 200)
	c.request("workflow_key_revoke_again", http.MethodDelete, path+"/"+id, owner, nil, 404)
	c.requestHeaders("workflow_key_revoked_bearer", http.MethodGet, "/v1/runs/missing-identity-test", nil, nil, 401, authz)
}

func runIdentitySSHKeyContracts(t *testing.T, c identityHTTPContract, owner, member *http.Cookie) {
	t.Helper()
	const path = "/api/me/ssh-keys"
	c.request("ssh_key_empty", http.MethodGet, path, owner, nil, 200)
	c.request("ssh_key_invalid", http.MethodPost, path, owner, map[string]string{"publicKey": "invalid"}, 400)
	key, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := ssh.NewPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	canonical := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
	fingerprint := ssh.FingerprintSHA256(pub)
	input := map[string]string{"publicKey": canonical + " fixture-laptop"}
	added := c.request("ssh_key_create", http.MethodPost, path, owner, input, 201)
	body := identityBody(t, added.Body)
	id, ok := body["id"].(float64)
	if !ok || id <= 0 || id != float64(uint(id)) {
		t.Fatal("SSH public key ID must be a positive integer")
	}
	normalize := func(row map[string]any) {
		t.Helper()
		if row["id"] != id || row["publicKey"] != canonical || row["fingerprint"] != fingerprint {
			t.Fatal("SSH key response differs from the normalized registered key")
		}
		row["id"], row["publicKey"], row["fingerprint"] = "<ssh-key-id>", "<canonical-public-key>", "<ssh-fingerprint>"
		normalizeIdentityTime(t, row, "createdAt", added.started, time.Now())
	}
	normalize(body)
	listed := c.request("ssh_key_list", http.MethodGet, path, owner, nil, 200)
	rows := identityArray(t, identityBody(t, listed.Body)["keys"])
	if len(rows) != 1 {
		t.Fatalf("active SSH public keys = %d, want one", len(rows))
	}
	normalize(identityBody(t, rows[0]))
	c.request("ssh_key_duplicate", http.MethodPost, path, member, input, 409)
	keyPath := path + "/" + strconv.FormatUint(uint64(id), 10)
	c.request("ssh_key_delete_other_user", http.MethodDelete, keyPath, member, nil, 404)
	c.request("ssh_key_delete", http.MethodDelete, keyPath, owner, nil, 200)
}
