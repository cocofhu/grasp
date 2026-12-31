package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/artifact"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	"github.com/cocofhu/grasp/plugins/artifact/httpapi"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	records "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func sharedCatalog(t *testing.T) (artifact.Outputs, string) {
	t.Helper()
	return catalogWithPeer(t, "chat-bob")
}

func catalogWithPeer(t *testing.T, peerID string) (artifact.Outputs, string) {
	t.Helper()
	db := databasetest.TemporarySQLite(t)
	sessions := records.NewRecords(db)
	out, err := registry.Register(registry.NewHost(), "artifact", artifact.Inputs{
		Project: artifacttest.Project{}, Replies: records.NewFileDeliveryReplies(db),
		DB: db, LockSession: sessions.LockSession, ArtifactPins: sessions, ArtifactSessions: sessions.ArtifactSessions,
	}, artifact.Register)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	var otherID string
	for _, owner := range []string{"alice", "bob"} {
		sessionID := "chat-" + owner
		if owner == "bob" {
			sessionID = peerID
		}
		row := conversationschema.Conversation{ID: sessionID, UserID: owner, Title: owner + " title"}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		for _, content := range []string{"previous", "current"} {
			id, err := out.Service.Save(ctx, sessionID, "same.txt", "text", owner+" "+content)
			if err != nil {
				t.Fatal(err)
			}
			if owner == "bob" {
				otherID = id
			}
		}
	}
	return out, otherID
}

// Every resource URL is user-controlled, including file IDs, revision IDs
// and archive paths. A shared catalog never grants access to another owner.
func TestCatalogIsolation(t *testing.T) {
	out, otherID := sharedCatalog(t)
	service, refs := out.Service, out.References
	ctx := t.Context()
	if _, err := refs.ArtifactReferenceRecord(ctx, "alice", otherID); !errors.Is(err, attachments.ErrReferenceNotFound) {
		t.Fatalf("foreign reference = %v", err)
	}
	if page, err := refs.SearchArtifactReferences(ctx, "alice", "", 1); err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].SessionID != "chat-alice" {
		t.Fatalf("picker %+v, %v", page, err)
	}
	engine := gin.New()
	cfg := httpapi.Config{
		Artifacts: checkedFiles{service, otherID, t}, User: func(*gin.Context) (string, bool) { return "alice", true },
		Session: func(c *gin.Context, id string) (conversationapi.SessionRecord, bool) {
			if id != "chat-alice" {
				c.AbortWithStatus(http.StatusNotFound)
				return conversationapi.SessionRecord{}, false
			}
			return conversationapi.SessionRecord{Title: "alice", CreatedAt: time.Now()}, true
		},
		WriteError: func(c *gin.Context, _ error) { c.AbortWithStatus(http.StatusNotFound) },
	}
	httpapi.RegisterArtifactCatalog(engine, cfg)
	httpapi.RegisterSessionArtifacts(engine.Group("/sessions/:id"), cfg)
	for _, endpoint := range []string{"GET /content", "GET /versions", "GET /versions/1/content", "GET /download", "GET /raw", "GET /download?revision=1", "GET /raw?revision=0", "HEAD /download", "HEAD /raw", "DELETE "} {
		method, path, _ := strings.Cut(endpoint, " ")
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/artifacts/"+otherID+path, nil)
		req.Header.Set("Range", "bytes=0-2")
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound || bytes.Contains(w.Body.Bytes(), []byte("bob")) || w.Header().Get("Content-Disposition") != "" || w.Header().Get("Content-Range") != "" {
			t.Fatalf("foreign %s: %d %q", endpoint, w.Code, w.Body)
		}
	}
	if owned, err := service.Owned(ctx, otherID, "bob"); err != nil || !owned {
		t.Fatal("foreign artifact removed")
	}
	for _, owner := range []string{"alice", "bob"} {
		for _, path := range []string{"/artifacts", "/artifacts/pack"} {
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, httptest.NewRequest("GET", "/sessions/chat-"+owner+path, nil))
			if owner == "bob" && w.Code != http.StatusNotFound || owner == "alice" && w.Code != http.StatusOK {
				t.Fatalf("%s %s: %d", owner, path, w.Code)
			}
		}
	}
}

// Fail at the storage boundary even if the handler later responds with 404.
type checkedFiles struct {
	attachments.Service
	forbiddenID string
	t           *testing.T
}

func (f checkedFiles) OpenFile(ctx context.Context, ref attachments.FileRef) (attachments.File, error) {
	if ref.ID == f.forbiddenID {
		f.t.Fatal("opened unauthorized stream")
	}
	return f.Service.OpenFile(ctx, ref)
}

func TestProjectArtifactReadsReauthorizeEachRevision(t *testing.T) {
	session := message.ProjectIDPrefix + "review"
	out, id := catalogWithPeer(t, session)
	allowed := true
	engine := gin.New()
	httpapi.RegisterArtifactCatalog(engine, httpapi.Config{
		Artifacts: out.Service, User: func(*gin.Context) (string, bool) { return "alice", true },
		Session: func(c *gin.Context, requested string) (conversationapi.SessionRecord, bool) {
			if !allowed || requested != session {
				c.AbortWithStatus(http.StatusNotFound)
				return conversationapi.SessionRecord{}, false
			}
			return conversationapi.SessionRecord{Shared: true}, true
		},
		WriteError: func(c *gin.Context, _ error) { c.AbortWithStatus(http.StatusNotFound) },
	})
	request := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(method, "/artifacts/"+id+path, nil))
		return w
	}
	if w := request(http.MethodDelete, ""); w.Code != http.StatusNotFound {
		t.Fatalf("delegated deletion: %d", w.Code)
	}
	for _, path := range []string{"/raw", "/download?revision=1"} {
		w := request(http.MethodGet, path)
		if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") || !strings.Contains(w.Body.String(), "bob") {
			t.Fatalf("shared read %s: %d %q %q", path, w.Code, w.Header().Get("Cache-Control"), w.Body)
		}
	}
	allowed = false
	for _, path := range []string{"/raw", "/download?revision=1", "/versions"} {
		if w := request(http.MethodGet, path); w.Code != http.StatusNotFound || w.Body.Len() != 0 {
			t.Fatalf("revoked read %s: %d %q", path, w.Code, w.Body)
		}
	}
}

func TestDrawerReadsOnlyItsListedHead(t *testing.T) {
	out, otherID := sharedCatalog(t)
	rows, err := out.Service.BySession(t.Context(), "chat-alice")
	if err != nil || len(rows) != 1 {
		t.Fatalf("artifacts = %v, %v", rows, err)
	}
	id := rows[0].ID
	engine := gin.New()
	httpapi.RegisterEmbeddedArtifacts(engine.Group("/sessions/:id"), httpapi.Config{
		Artifacts: checkedFiles{out.Service, otherID, t},
		WriteError: func(c *gin.Context, err error) {
			var e *apperr.Error
			if !errors.As(err, &e) {
				t.Fatal(err)
			}
			c.AbortWithStatus(e.Status)
		},
	})
	for _, tc := range []struct {
		query  string
		status int
		want   string
	}{
		{"", 200, id},
		{"?artifactId=" + id + "&revision=2", 200, "alice current"},
		{"?artifactId=" + id + "&revision=1", 404, ""},
		{"?artifactId=" + otherID + "&revision=2", 404, ""},
		{"?artifactId=" + id, 400, ""},
		{"?revision=2", 400, ""},
		{"?artifactId=" + id + "&revision=", 400, ""},
		{"?artifactId=" + id + "&revision=0", 400, ""},
	} {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/sessions/chat-alice/artifacts"+tc.query, nil))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.want) || strings.Contains(w.Body.String(), "bob") {
			t.Errorf("%q got %d %q", tc.query, w.Code, w.Body.String())
		}
	}
}
