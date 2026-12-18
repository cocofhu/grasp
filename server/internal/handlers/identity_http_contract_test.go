package handlers_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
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
