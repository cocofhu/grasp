package projectchat

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
)

func TestRegistrationUsesBoundWorkspace(t *testing.T) {
	if _, err := parseCatalog(json.RawMessage(`[{"name":"register_artifact"}]`)); err == nil {
		t.Fatal("missing file limit")
	}
	tools, err := parseCatalog(json.RawMessage(`[{"name":"register_artifact","x-grasp-max-bytes":4}]`))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "workspace")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	fd, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fd.Close() }()
	if err := tools.bindRoot(fd, dir); err != nil {
		t.Fatal(err)
	}
	defer tools.closeRoot()
	if err := os.Rename(dir, dir+"-old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new"), []byte("next"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir+"-old", "large"), []byte("large"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir+"-old", "fifo"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../workspace", filepath.Join(dir+"-old", "sibling")); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unauthorized upload reached listener") }))
	defer server.Close()
	var slot platformSlot
	prepareAccess(t, &slot, server.URL, 1)
	defer slot.clear()
	for _, args := range []string{
		`{"path":"new","operation_id":"op"}`, `{"path":"fifo","operation_id":"op"}`, `{"path":"sibling/new","operation_id":"op"}`,
		`{"path":"large","operation_id":"op"}`, `{"path":"../workspace/new","operation_id":"op"}`, `{"path":"a","content":"inline"}`,
		`{"path":"new","operation_id":1}`, `{"path":"new","operation_id":"op","name":"a/b"}`, `{"path":"new"}`,
	} {
		req := mcpRequest{Method: "tools/call", Params: json.RawMessage(`{"name":"register_artifact","arguments":` + args + `}`)}
		if result := tools.dispatch(t.Context(), nil, req); result != nil {
			t.Fatal("no active turn")
		}
		got, _ := json.Marshal(tools.dispatch(t.Context(), slot.pin(), req))
		if !strings.Contains(string(got), `"isError":true`) {
			t.Fatalf("%s: %s", args, got)
		}
	}
}

func TestRegistrationVerifiesServerReceipt(t *testing.T) {
	receipt := func(id string, rev int, name string, size int, digest string) json.RawMessage {
		file := fmt.Sprintf(`{"artifactId":%q,"revision":%d,"name":%q,"sizeBytes":%d,"sha256":%q}`, id, rev, name, size, digest)
		data, _ := json.Marshal(map[string]any{"content": []map[string]string{{"text": file}}})
		return data
	}
	if checkedReceipt(receipt("id", 2, "doc", 3, "abc"), "doc", 3, "abc") == nil {
		t.Fatal("valid receipt rejected")
	}
	for _, data := range []json.RawMessage{nil, receipt("", 1, "doc", 3, "abc"), receipt("id", 0, "doc", 3, "abc"), receipt("id", 1, "other", 3, "abc"), receipt("id", 1, "doc", 2, "abc"), receipt("id", 1, "doc", 3, "def")} {
		if checkedReceipt(data, "doc", 3, "abc") != nil {
			t.Fatal("mismatched receipt accepted")
		}
	}
}

func TestSendArtifactWorkspaceAndRevision(t *testing.T) {
	tools, err := parseCatalog(json.RawMessage(`[{"name":"send_artifact","x-grasp-max-bytes":16}]`))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fd, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fd.Close() }()
	if err := tools.bindRoot(fd, dir); err != nil {
		t.Fatal(err)
	}
	defer tools.closeRoot()
	name := "report (1).zip"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("zip"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(name, filepath.Join(dir, "inside")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/hosts", filepath.Join(dir, "escape")); err != nil {
		t.Fatal(err)
	}
	var uploads, existing atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		if r.Header.Get("Content-Type") == "application/json" {
			existing.Add(1)
			if !bytes.Contains(body, []byte(`"revision":9007199254740993`)) || bytes.Contains(body, []byte(`"path"`)) {
				t.Errorf("wrong revision request: %s", body)
			}
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"isError":false}}`)
			return
		}
		uploads.Add(1)
		meta, err := base64.RawURLEncoding.DecodeString(r.Header.Get("X-Grasp-Artifact"))
		if err != nil || strings.Contains(string(meta), `"path"`) || !strings.Contains(string(meta), `"name":"send_artifact"`) || !strings.Contains(string(meta), `"caption":"archive"`) || string(body) != "zip" || r.Header.Get("Expect") != "100-continue" {
			t.Errorf("wrong send envelope: %s %q %v", meta, body, err)
		}
		file := fmt.Sprintf(`{"artifactId":"file","revision":1,"sizeBytes":3,"name":%q,"sha256":"%x"}`, name, sha256.Sum256(body))
		_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"result":{"isError":false,"content":[{"text":%q}]}}`, file)
	}))
	defer server.Close()
	var slot platformSlot
	prepareAccess(t, &slot, server.URL, 1)
	defer slot.clear()
	send := func(args string) string {
		req := mcpRequest{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "tools/call", Params: json.RawMessage(`{"name":"send_artifact","arguments":` + args + `}`)}
		if got := tools.dispatch(t.Context(), nil, req); got != nil {
			t.Fatalf("sent without an active turn: %v", got)
		}
		data, _ := json.Marshal(tools.dispatch(t.Context(), slot.pin(), req))
		return string(data)
	}
	for _, args := range []string{
		`{"path":"inside","operation_id":"a","artifact_id":"file","revision":1}`,
		`{"path":"inside","operation_id":"a","revision":1}`, `{"path":"inside","operation_id":"a","artifact_id":"file"}`,
		`{"path":"inside","operation_id":"a","caption":null}`, `{"path":"inside","operation_id":"a","name":false}`,
		`{"path":"inside"}`, `{"path":"inside","operation_id":"a","sessionId":"other"}`,
		`{"path":" ","operation_id":"a"}`, `{"path":7,"operation_id":"a"}`, `{"path":"escape","operation_id":"a"}`,
		`{"path":"../outside","operation_id":"a"}`, `{"path":"missing","operation_id":"a"}`, `{"path":".","operation_id":"a"}`,
		`{"path":"./","operation_id":"a"}`, `{"path":"./../outside","operation_id":"a"}`,
		`{"path":"./escape","operation_id":"a"}`, `{"path":"./child/../inside","operation_id":"a"}`,
		`{"path":"././inside","operation_id":"a"}`, `{"path":".//inside","operation_id":"a"}`,
		fmt.Sprintf(`{"path":%q,"operation_id":"a"}`, "./"+filepath.Join(dir, name)),
		`{"path":"/tmp/outside","operation_id":"a"}`, `{"path":"report\\n.md","operation_id":"a"}`,
	} {
		if got := send(args); !strings.Contains(got, `"isError":true`) {
			t.Errorf("invalid %s: %s", args, got)
		}
	}
	paths := []string{name, filepath.Join(dir, name), "inside", "./" + name}
	for i, path := range paths {
		if got := send(fmt.Sprintf(`{"path":%q,"name":%q,"operation_id":"op-%d","caption":"archive"}`, path, name, i)); !strings.Contains(got, `"isError":false`) {
			t.Fatal(got)
		}
	}
	if got := send(`{"artifact_id":"file","revision":9007199254740993,"operation_id":"B"}`); !strings.Contains(got, `"isError":false`) || int(uploads.Load()) != len(paths) || existing.Load() != 1 {
		t.Fatalf("result %s, uploads %d, existing %d", got, uploads.Load(), existing.Load())
	}
}
