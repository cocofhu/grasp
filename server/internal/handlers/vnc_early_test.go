package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest"
	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/browser"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/gateway/sandboxtest"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	sandboxschema "github.com/cocofhu/grasp/internal/sandbox/schema"
	"github.com/cocofhu/grasp/internal/sandboxops/resident"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
)

func TestSandboxVNCRecycledAndBadHost(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := databasetest.OpenSQLiteTest(t.TempDir() + "/vnc3.db")
	if err != nil {
		t.Fatal(err)
	}
	fg := sandboxtest.New(t)
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	skills := agentcatalogtest.New(t.TempDir())
	hostMCP := mcp.NewHost(mcp.NewArtifactStore(artifact.New(db, 0).API()))
	sbx := resident.New(db, mgr, skills, hostMCP, resident.Options{Max: 2, IdleTTL: time.Minute}, ledgertest.Writer(db))
	bsvc := browser.New(&nopSandboxExec{}, browser.Config{})
	h := &Handlers{Browser: bsvc, Sbx: sbx}
	r := gin.New()
	r.GET("/ws/sandboxes/:sandboxId/vnc", h.SandboxVNC)

	row := sandboxschema.Sandbox{Name: "sb-gone", ProjectID: new("vnc"), ProjectOwner: "alice", Status: "running"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	// not in gateway → recycled
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ws/sandboxes/"+utoa(row.ID)+"/vnc", nil))
	if w.Code != http.StatusGone {
		t.Fatalf("gone: %d %s", w.Code, w.Body.String())
	}
}

func utoa(u uint) string {
	return stringsForUint(u)
}

func stringsForUint(u uint) string {
	if u == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for u > 0 {
		i--
		b[i] = byte('0' + u%10)
		u /= 10
	}
	return string(b[i:])
}

func TestPagePersistedEvents(t *testing.T) {
	ev := []models.AcpEvent{{Kind: "a"}, {Kind: "b"}, {Kind: "c"}, {Kind: "d"}}
	page, cur, more := pagePersistedEvents(ev, "", 2)
	if len(page) != 2 || cur == "" || !more {
		t.Fatalf("first: %+v cur=%s more=%v", page, cur, more)
	}
	page, cur, more = pagePersistedEvents(ev, cur, 2)
	if len(page) != 2 {
		t.Fatalf("second: %+v cur=%s more=%v", page, cur, more)
	}
	page, _, more = pagePersistedEvents(ev, "bad", 2)
	if page != nil || more {
		t.Fatal("bad cursor")
	}
	page, _, more = pagePersistedEvents(nil, "", 2)
	if page != nil || more {
		t.Fatal("empty")
	}
}
