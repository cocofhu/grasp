package projectchat

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
