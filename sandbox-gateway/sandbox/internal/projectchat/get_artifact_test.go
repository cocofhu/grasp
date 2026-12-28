package projectchat

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

const versionBytes = "old\x00payload"

var getRequest = mcpRequest{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "tools/call", Params: json.RawMessage(`{"name":"get_artifact","arguments":{"artifact_id":"art","revision":2}}`)}

func versionManifest() artifactManifest {
	return artifactManifest{ID: "art", Revision: 2, Name: "../report.pdf", Size: int64(len(versionBytes)), Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(versionBytes)))}
}

func writeManifest(w http.ResponseWriter, m artifactManifest) {
	raw, _ := json.Marshal(m)
	_ = json.NewEncoder(w).Encode(mcpResponse{JSONRPC: "2.0", ID: json.RawMessage("1"), Result: map[string]any{"content": []map[string]string{{"type": "text", "text": string(raw)}}}})
}

func writeDownload(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Trailer", "X-Grasp-Complete")
	_, _ = io.WriteString(w, body)
	w.Header().Set("X-Grasp-Complete", "1")
}

func getTools(t *testing.T, cache *artifactCache, endpoint string, epoch int64) (*toolCatalog, *platformSlot) {
	t.Helper()
	tools, err := parseCatalog(json.RawMessage(`[{"name":"get_artifact"}]`))
	if err != nil {
		t.Fatal(err)
	}
	tools.cache = cache
	slot := &platformSlot{}
	prepareAccess(t, slot, endpoint, epoch)
	t.Cleanup(slot.clear)
	return tools, slot
}

func localPath(t *testing.T, result any) string {
	t.Helper()
	raw, err := json.Marshal(result)
	var reply struct {
		Content []struct{ Text string }
		IsError bool
	}
	var file struct {
		artifactManifest
		Path string
	}
	if err != nil || json.Unmarshal(raw, &reply) != nil || reply.IsError || len(reply.Content) != 1 || json.Unmarshal([]byte(reply.Content[0].Text), &file) != nil || file.artifactManifest != versionManifest() || !filepath.IsAbs(file.Path) || filepath.Base(file.Path) != versionManifest().key() {
		t.Fatalf("invalid local result %s", raw)
	}
	data, err := os.ReadFile(file.Path)
	if err != nil || string(data) != versionBytes {
		t.Fatalf("wrong cached bytes %q: %v", data, err)
	}
	return file.Path
}

func TestGetArtifactSharedCacheAndRevocation(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	var cache artifactCache
	var revoked atomic.Bool
	var downloads, requests atomic.Int32
	started, finish := make(chan struct{}), make(chan struct{})
	ready := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.Header.Get("Authorization") {
		case "Bearer synthetic-scope-1":
		case "Bearer synthetic-scope-2":
			if revoked.Load() {
				w.WriteHeader(403)
				return
			}
			defer func() {
				select {
				case ready <- struct{}{}:
				default:
				}
			}()
		default:
			w.WriteHeader(403)
			return
		}
		if r.Header.Get("Accept") == "application/octet-stream" {
			if downloads.Add(1) == 1 {
				close(started)
				<-finish
			}
			writeDownload(w, versionBytes)
			return
		}
		writeManifest(w, versionManifest())
	}))
	defer server.Close()
	a, sa := getTools(t, &cache, server.URL, 1)
	b, sb := getTools(t, &cache, server.URL, 2)
	c, sc := getTools(t, &cache, server.URL, 3)
	ctx := t.Context()
	results := make(chan any, 16)
	go func() { results <- a.dispatch(ctx, sa.pin(), getRequest) }()
	<-started
	waiter := make(chan any, 1)
	byVersion := getRequest
	byVersion.Params = json.RawMessage(`{"name":"get_artifact","arguments":{"artifact_id":"art@2"}}`)
	go func() { waiter <- b.dispatch(ctx, sb.pin(), byVersion) }()
	<-ready
	for range 15 {
		go func() { results <- a.dispatch(ctx, sa.pin(), getRequest) }()
	}
	revoked.Store(true)
	close(finish)
	if got := <-waiter; got != nil {
		t.Fatalf("revoked waiter received %v", got)
	}
	path := localPath(t, <-results)
	for range 15 {
		if localPath(t, <-results) != path {
			t.Fatal("duplicated cache path")
		}
	}
	if c.dispatch(ctx, sc.pin(), getRequest) != nil || b.dispatch(ctx, sb.pin(), getRequest) != nil {
		t.Fatal("unauthorized cache hit")
	}
	revoked.Store(false)
	ref := getRequest
	ref.Params = json.RawMessage(`{"name":"get_artifact","arguments":{"ref":"fixed"}}`)
	if localPath(t, b.dispatch(ctx, sb.pin(), ref)) != path || downloads.Load() != 1 {
		t.Fatalf("not shared: %d downloads", downloads.Load())
	}
	old := sa.pin()
	prepareAccess(t, sa, server.URL, 4)
	count := requests.Load()
	if a.dispatch(ctx, old, getRequest) != nil || requests.Load() != count || a.dispatch(ctx, sa.pin(), getRequest) != nil {
		t.Fatal("cross-turn replay")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != versionBytes {
		t.Fatal("revocation removed a local copy")
	}
}

func TestGetArtifactInterruptedStreamAndRepair(t *testing.T) {
	for _, failure := range []string{"short", "corrupt", "long", "missing-trailer", "transport", "denied"} {
		t.Run(failure, func(t *testing.T) {
			t.Setenv("TMPDIR", t.TempDir())
			var cache artifactCache
			var downloads atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Accept") != "application/octet-stream" {
					writeManifest(w, versionManifest())
					return
				}
				if downloads.Add(1) > 1 {
					writeDownload(w, versionBytes)
					return
				}
				switch failure {
				case "short":
					writeDownload(w, versionBytes[:3])
				case "long":
					writeDownload(w, versionBytes+"!")
				case "corrupt":
					writeDownload(w, strings.Repeat("x", len(versionBytes)))
				case "missing-trailer":
					w.Header().Set("Content-Type", "application/octet-stream")
					_, _ = io.WriteString(w, versionBytes)
				case "transport":
					w.Header().Set("Content-Type", "application/octet-stream")
					_, _ = io.WriteString(w, versionBytes[:3])
					w.(http.Flusher).Flush()
					panic(http.ErrAbortHandler)
				case "denied":
					w.WriteHeader(401)
				}
			}))
			defer server.Close()
			tools, slot := getTools(t, &cache, server.URL, 1)
			get := func() any { return tools.dispatch(t.Context(), slot.pin(), getRequest) }
			if got := get(); got != nil {
				t.Fatalf("bad download returned %v", got)
			}
			if entries, err := os.ReadDir(cache.dir); err != nil || len(entries) != 0 {
				t.Fatalf("unpublished files: %v %v", entries, err)
			}
			path := localPath(t, get())
			if err := os.WriteFile(path, []byte(strings.Repeat("x", len(versionBytes))), 0600); err != nil {
				t.Fatal(err)
			}
			if localPath(t, get()) != path || downloads.Load() != 3 {
				t.Fatal("same-size corruption was not repaired")
			}
		})
	}
}

func TestGetArtifactReplacedPath(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	var cache artifactCache
	m := versionManifest()
	ctx := t.Context()
	fetch := func(w io.Writer) error { _, err := io.WriteString(w, versionBytes); return err }
	obtain := func() string {
		path, err := cache.obtain(ctx, m, func() bool { return true }, fetch)
		if err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != versionBytes {
			t.Fatal("invalid returned path")
		}
		return path
	}
	path := obtain()
	target := filepath.Join(t.TempDir(), "target")
	if os.WriteFile(target, []byte(versionBytes), 0600) != nil || os.Remove(path) != nil || os.Symlink(target, path) != nil {
		t.Fatal("replace file")
	}
	if obtain() != path {
		t.Fatal("unexpected cache key")
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		t.Fatal("accepted a symlink")
	}
	for _, swap := range []func(){
		func() {
			if os.WriteFile(path, []byte("replacement"), 0600) != nil {
				t.Fatal("replace content")
			}
		},
		func() {
			if os.Rename(cache.dir, cache.dir+"-old") != nil || os.Symlink(filepath.Dir(target), cache.dir) != nil {
				t.Fatal("replace root")
			}
		},
	} {
		got, err := cache.obtain(ctx, m, func() bool { swap(); return true }, fetch)
		if err == nil || got != "" {
			t.Fatalf("returned replaced path %q", got)
		}
		path = obtain()
	}
	if entries, err := os.ReadDir(filepath.Dir(target)); err != nil || len(entries) != 1 {
		t.Fatal("wrote through replaced cache directory")
	}
}

func TestGetArtifactRevokedDuringDownload(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	var cache artifactCache
	var denied atomic.Bool
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if denied.Load() {
			w.WriteHeader(403)
			return
		}
		if r.Header.Get("Accept") == "application/octet-stream" {
			once.Do(func() { denied.Store(true) })
			writeDownload(w, versionBytes)
			return
		}
		writeManifest(w, versionManifest())
	}))
	defer server.Close()
	tools, slot := getTools(t, &cache, server.URL, 1)
	if got := tools.dispatch(t.Context(), slot.pin(), getRequest); got != nil {
		t.Fatalf("returned after revocation: %v", got)
	}
	if entries, err := os.ReadDir(cache.dir); err != nil || len(entries) != 0 {
		t.Fatalf("published after revocation: %v %v", entries, err)
	}
	denied.Store(false)
	localPath(t, tools.dispatch(t.Context(), slot.pin(), getRequest))
}

func TestGetArtifactCanceledWaiterAndBadManifest(t *testing.T) {
	var cache artifactCache
	release, _ := cache.acquire(t.Context(), "file")
	defer release()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, _ := cache.acquire(ctx, "file"); got != nil {
		t.Fatal("ignored cancellation")
	}
	for _, bad := range []func(*artifactManifest){
		func(m *artifactManifest) { m.ID = "other" }, func(m *artifactManifest) { m.Revision++ }, func(m *artifactManifest) { m.Size = -1 }, func(m *artifactManifest) { m.Digest = strings.Repeat("z", 64) },
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m := versionManifest()
			bad(&m)
			writeManifest(w, m)
		}))
		tools, slot := getTools(t, &cache, server.URL, 1)
		if got := tools.dispatch(t.Context(), slot.pin(), getRequest); got != nil || cache.dir != "" {
			t.Fatal("checked cache for an invalid manifest")
		}
		server.Close()
	}
}
