package mcp

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
)

func pngB64() string {
	return base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n"))
}

func htmlB64() string {
	return base64.StdEncoding.EncodeToString([]byte("<!doctype html>"))
}

func TestWriteArtifactKindValidation(t *testing.T) {
	plugintest.Requires(t, "artifact")
	store := &memStore{}
	h := newToolHost(store)
	sessionID := "kind-session"
	tok := grantScope(h, sessionID)
	h.SetActiveSession(sessionID, &grantsapi.AgentCapabilities{Tools: []string{"write_artifact"}})

	assertErrContains := func(t *testing.T, body, substr string) {
		t.Helper()
		resp := call(t, h, sessionID, tok, body)
		result := resp["result"].(map[string]any)
		if result["isError"] != true {
			t.Fatalf("want isError, got: %v", resp)
		}
		text := result["content"].([]any)[0].(map[string]any)["text"].(string)
		if !strings.Contains(text, substr) {
			t.Fatalf("error text %q missing %q", text, substr)
		}
	}

	assertOK := func(t *testing.T, body, name, wantKind string) {
		t.Helper()
		resp := call(t, h, sessionID, tok, body)
		result := resp["result"].(map[string]any)
		if result["isError"] == true {
			t.Fatalf("want success, got: %v", resp)
		}
		if got := store.kindOf(sessionID, name); got != wantKind {
			t.Fatalf("stored kind for %q = %q, want %q", name, got, wantKind)
		}
	}

	assertErrContains(t,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"write_artifact","arguments":{"name":"page.html","content":"<html/>","kind":"image"}}}`,
		"artifact-upload",
	)
	if _, ok := store.Get(t.Context(), sessionID, "page.html"); ok {
		t.Fatal("page.html must not be stored after kind=image failure")
	}

	assertOK(t,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"write_artifact","arguments":{"name":"page.html","content":"<html>ok</html>","kind":"html"}}}`,
		"page.html", "html",
	)

	assertOK(t,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"write_artifact","arguments":{"name":"page.html","content":"<html>inferred</html>"}}}`,
		"page.html", "html",
	)

	assertErrContains(t,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"write_artifact","arguments":{"name":"shot-1.png","content":"PNG","kind":"image"}}}`,
		"artifact-upload",
	)
	assertErrContains(t,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"write_artifact","arguments":{"name":"note.md","content":"x","kind":"image"}}}`,
		"artifact-upload",
	)
	if _, ok := store.Get(t.Context(), sessionID, "shot-1.png"); ok {
		t.Fatal("shot-1.png must not be stored via write_artifact")
	}

	// An explicit text kind can override the default extension.
	assertOK(t,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"write_artifact","arguments":{"name":"page.html","content":"hi","kind":"markdown"}}}`,
		"page.html", "markdown",
	)
	assertOK(t,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"write_artifact","arguments":{"name":"note.md","content":"hi","kind":"markdown"}}}`,
		"note.md", "markdown",
	)
}

func TestUploadImageArtifactChannel(t *testing.T) {
	plugintest.Requires(t, "artifact")
	store := &memStore{}
	h := newToolHost(store)
	sessionID := "upload-session"
	tok := grantScope(h, sessionID)
	h.SetActiveSession(sessionID, &grantsapi.AgentCapabilities{Tools: []string{"write_artifact", "upload_image_artifact"}})

	// Hidden from agent tool list.
	list := call(t, h, sessionID, tok, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	tools, _ := list["result"].(map[string]any)["tools"].([]any)
	for _, tool := range tools {
		m, _ := tool.(map[string]any)
		if m["name"] == "upload_image_artifact" {
			t.Fatal("upload_image_artifact must not appear in tools/list")
		}
	}

	// write_artifact still rejects images.
	failResp := call(t, h, sessionID, tok, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"write_artifact","arguments":{"name":"shot.png","content":"PNG","kind":"image"}}}`)
	if failResp["result"].(map[string]any)["isError"] != true {
		t.Fatalf("write_artifact image should fail: %v", failResp)
	}

	// upload_image_artifact succeeds (simulates artifact-upload CLI).
	okResp := call(t, h, sessionID, tok, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"upload_image_artifact","arguments":{"name":"shot-e2e.png","content":"`+pngB64()+`"}}}`)
	if okResp["result"].(map[string]any)["isError"] == true {
		t.Fatalf("upload_image_artifact failed: %v", okResp)
	}
	if got := store.kindOf(sessionID, "shot-e2e.png"); got != "image" {
		t.Fatalf("stored kind = %q, want image", got)
	}

	// The bytes must describe an actual image.
	invalid := call(t, h, sessionID, tok, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"upload_image_artifact","arguments":{"name":"photo.png","content":"`+htmlB64()+`"}}}`)
	if invalid["result"].(map[string]any)["isError"] != true {
		t.Fatal("non-image upload accepted")
	}

	// Empty content rejected.
	empty := call(t, h, sessionID, tok, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"upload_image_artifact","arguments":{"name":"empty.png","content":""}}}`)
	if empty["result"].(map[string]any)["isError"] != true {
		t.Fatalf("empty content upload should fail: %v", empty)
	}

	// Wrong token rejected.
	if _, failed := h.runTool(t.Context(), sessionID, "wrong-token", "upload_image_artifact", map[string]any{"name": "nope.png", "content": pngB64()}); !failed {
		t.Fatal("unauthorized upload should fail")
	}
}
