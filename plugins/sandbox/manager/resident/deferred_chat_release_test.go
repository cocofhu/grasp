package resident

import (
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestRetryChatReleasesKeepsOnlyFailedChat(t *testing.T) {
	db := newTestDB(t)
	srv, _ := sandboxtest.ACPServer(t)
	defer srv.Close()
	var callsA, callsB atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			switch r.URL.Path {
			case "/api/chat-bindings/worker-a":
				if callsA.Add(1) == 1 {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
			case "/api/chat-bindings/worker-b":
				callsB.Add(1)
			}
		}
		srv.Config.Handler.ServeHTTP(w, r)
	}))
	defer proxy.Close()
	ds := &dockerState{acpPort: proxy.Listener.Addr().(*net.TCPAddr).Port}
	svc := newSandboxService(t, db, ds)
	id := assertConcurrentProjectStart(t, svc, "project", nil)
	if err := svc.WaitReady(t.Context(), id, nil); err != nil {
		t.Fatal(err)
	}
	pending := sandboxschema.Sandbox{PendingChatReleases: []string{"worker-a", "worker-b"}}
	if err := db.Model(&sandboxschema.Sandbox{}).Where("id = ?", id).Select("pending_chat_releases").UpdateColumns(&pending).Error; err != nil {
		t.Fatal(err)
	}
	for _, want := range [][]string{{"worker-a"}, nil} {
		svc.observeProjectPauses(t.Context())
		row, err := svc.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(row.PendingChatReleases, want) {
			t.Fatalf("remaining releases %v, want %v", row.PendingChatReleases, want)
		}
	}
	if callsA.Load() != 2 || callsB.Load() != 1 {
		t.Fatal("an unrelated cleanup replayed")
	}
}
