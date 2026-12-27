package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	"github.com/cocofhu/grasp/plugins/desktop-browser/browser"
	httpapi "github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

func TestSandboxAudioEarlyFailures(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := databasetest.OpenSQLiteTest(t.TempDir() + "/audio.db")
	if err != nil {
		t.Fatal(err)
	}
	fg := sandboxtest.New(t)
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	skills := agentcatalogtest.New(t.TempDir())
	hostMCP := mcptest.NewHost()
	sbx := resident.New(sandboxtest.ResidentStores(db), mgr, skills, hostMCP, resident.Options{Max: 2, IdleTTL: time.Minute}, ledgertest.Writer(db))
	bsvc := browser.New(nil, browser.Config{})

	r := gin.New()
	r.Use(desktopViewerSession("alice"))
	r.GET("/a-nil-browser/:sandboxId", (newHandlers(&httpapi.Handlers{Sbx: sbx}, nil)).SandboxAudio)
	r.GET("/a-nil-sbx/:sandboxId", (newHandlers(&httpapi.Handlers{}, bsvc)).SandboxAudio)
	r.GET("/a/:sandboxId", (newHandlers(&httpapi.Handlers{Sbx: sbx}, bsvc)).SandboxAudio)

	stopped := sandboxschema.Sandbox{Name: "sb-stopped", ProjectID: "audio", ProjectOwner: "alice", Status: "stopped"}
	if err := db.Create(&stopped).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/a-nil-browser/1", http.StatusServiceUnavailable},
		{"/a-nil-sbx/1", http.StatusServiceUnavailable},
		{"/a/bad", http.StatusBadRequest},
		{"/a/99", http.StatusNotFound},
		// A stopped sandbox is not woken for sound.
		{"/a/" + utoa(stopped.ID), http.StatusGone},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code != tc.want {
			t.Fatalf("%s: want %d got %d %s", tc.path, tc.want, w.Code, w.Body.String())
		}
	}
}

func TestServeDesktopAudioRelaysBinary(t *testing.T) {
	gin.SetMode(gin.TestMode)
	viewerLeft := make(chan struct{}, 1)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audio" {
			http.NotFound(w, r)
			return
		}
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.WriteMessage(websocket.TextMessage, []byte("ignored"))
		_ = c.WriteMessage(websocket.BinaryMessage, []byte{1, 2, 3, 4})
		if _, _, err := c.ReadMessage(); err != nil {
			viewerLeft <- struct{}{}
		}
	}))
	defer up.Close()
	upURL := "ws" + strings.TrimPrefix(up.URL, "http")

	r := gin.New()
	open := func(path string) func() (*websocket.Conn, error) {
		return func() (*websocket.Conn, error) {
			conn, _, err := websocket.DefaultDialer.DialContext(t.Context(), upURL+path, nil)
			return conn, err
		}
	}
	r.GET("/ok", func(c *gin.Context) { serveDesktopAudio(c, open("/audio")) })
	r.GET("/down", func(c *gin.Context) { serveDesktopAudio(c, open("/nope")) })
	srv := httptest.NewServer(r)
	defer srv.Close()
	base := "ws" + strings.TrimPrefix(srv.URL, "http")

	_, resp, err := websocket.DefaultDialer.Dial(base+"/down", nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("down: want 503, got %v %v", resp, err)
	}

	conn, _, err := websocket.DefaultDialer.Dial(base+"/ok", nil)
	if err != nil {
		t.Fatal(err)
	}
	typ, data, err := conn.ReadMessage()
	if err != nil || typ != websocket.BinaryMessage || string(data) != "\x01\x02\x03\x04" {
		t.Fatalf("frame type=%d data=%v err=%v", typ, data, err)
	}
	conn.Close()
	select {
	case <-viewerLeft:
	case <-time.After(3 * time.Second):
		t.Fatal("upstream not closed after viewer left")
	}

	// A plain (non-upgrade) request reaches the upstream but stops at the upgrader.
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ok", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("plain GET: %d", w.Code)
	}
}
