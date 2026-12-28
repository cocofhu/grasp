package mcptest

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// RegistrationRequest emulates the binary envelope emitted by the Runner.
// Use a real Runner for path resolution, stream failures and provider round trips.
func RegistrationRequest(t testing.TB, session, token string, name, operation any, data []byte) *http.Request {
	t.Helper()
	return UploadRequest(t, session, token, "register_artifact", name, operation, data)
}

func UploadRequest(t testing.TB, session, token, tool string, name, operation any, data []byte) *http.Request {
	t.Helper()
	meta, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
		"name": tool, "arguments": map[string]any{"name": name, "operation_id": operation, "sha256": fmt.Sprintf("%x", sha256.Sum256(data))},
	}})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/mcp/sessions/"+session, bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/octet-stream")
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("X-Grasp-Artifact", base64.RawURLEncoding.EncodeToString(meta))
	return r
}
