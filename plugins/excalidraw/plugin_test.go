package excalidraw_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/registry"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/artifact"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/excalidraw"
	"github.com/cocofhu/grasp/plugins/excalidraw/api"
	"github.com/cocofhu/grasp/plugins/excalidraw/routes"
	"github.com/cocofhu/grasp/plugins/excalidraw/tools"
	"github.com/cocofhu/grasp/plugins/http/mount"
)

type project struct{ artifacttest.Project }

func (project) ArtifactWriteScope(_ context.Context, id, actor string) (attachments.Turn, error) {
	if id != "chat" || actor != "alice" && actor != "" {
		return attachments.Turn{}, context.Canceled
	}
	scope := attachments.Turn{SessionID: id, ChatID: id}
	if actor == "" {
		scope.TurnID = "turn"
	}
	return scope, nil
}

type principal struct{}

func (principal) ConversationUser() func(*gin.Context) (string, bool) {
	return func(*gin.Context) (string, bool) { return "alice", true }
}

func (principal) APIErrorWriter() func(*gin.Context, error) {
	return func(c *gin.Context, err error) {
		var failure *apperr.Error
		if errors.As(err, &failure) {
			c.JSON(failure.Status, gin.H{"code": failure.Code})
			return
		}
		c.Status(500)
	}
}

func setup(t *testing.T) (toolapi.Tool, *gin.Engine) {
	t.Helper()
	db := databasetest.TemporarySQLite(t)
	if err := db.Create(&conversationschema.Conversation{ID: "chat", UserID: "alice"}).Error; err != nil {
		t.Fatal(err)
	}
	records := conversation.NewRecords(db)
	files, err := artifact.Register(registry.Env{}, artifact.Inputs{
		Project: project{}, DB: db, Replies: conversation.NewFileDeliveryReplies(db),
		LockSession: records.LockSession, ArtifactPins: records, ArtifactSessions: records.ArtifactSessions,
	})
	if err != nil {
		t.Fatal(err)
	}
	plugin, err := excalidraw.Register(registry.Env{}, excalidraw.Inputs{Writer: files.Writer, RequireBase: files.RequireBase})
	if err != nil {
		t.Fatal(err)
	}
	server := gin.New()
	routes.Mount(mount.Groups{Conversation: server.Group("/api/conversations/:id")}, principal{}, routes.Inputs{Editor: plugin.Editor})
	return tools.Bind(tools.Inputs{Editor: plugin.Editor})[0], server
}

func save(handler http.Handler, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/conversations/chat/artifacts/excalidraw", strings.NewReader(body))
	handler.ServeHTTP(w, req)
	return w
}

func TestDiagramRoundTrip(t *testing.T) {
	tool, server := setup(t)
	args := map[string]any{"name": "design.excalidraw", "base_revision": 0, "scene": map[string]any{"type": "excalidraw", "elements": []any{}}}
	call := toolapi.Invocation{SessionID: "chat", Token: "bound", HasTool: func(key string) bool { return key == "save_excalidraw" }, Arguments: args}
	initial, failed := tool.Call(t.Context(), call)
	var receipt api.Receipt
	if failed || json.Unmarshal([]byte(initial), &receipt) != nil || receipt.Revision != 1 || receipt.ArtifactID == "" {
		t.Fatalf("tool creation: %s", initial)
	}
	args["artifact_id"], args["base_revision"] = receipt.ArtifactID, 1
	args["scene"] = map[string]any{"type": "excalidraw", "elements": []any{map[string]any{"type": "rectangle", "width": 100}}}
	body, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	web := save(server, string(body))
	if web.Code != 200 || json.Unmarshal(web.Body.Bytes(), &receipt) != nil || receipt.Revision != 2 {
		t.Fatalf("browser save: %d, %s", web.Code, web.Body)
	}
	if msg, failed := tool.Call(t.Context(), call); !failed || !strings.Contains(msg, "artifact_revision_conflict") {
		t.Fatal("stale tool write", msg)
	}
	args["base_revision"] = 2
	args["scene"] = map[string]any{"type": "excalidraw", "elements": []any{map[string]any{"type": "ellipse"}}}
	if msg, failed := tool.Call(t.Context(), call); failed || !strings.Contains(msg, `"revision":3`) {
		t.Fatal("conditional update", msg)
	}
	web = save(server, string(body))
	if web.Code != 409 || !strings.Contains(web.Body.String(), "artifact_revision_conflict") {
		t.Fatalf("stale browser save: %d, %s", web.Code, web.Body)
	}
}

func TestRejectBadDocumentAndUnprivilegedCalls(t *testing.T) {
	tool, server := setup(t)
	const valid = `{"name":"a.excalidraw","base_revision":0,"scene":{"type":"excalidraw","elements":[]}}`
	for _, body := range []string{
		valid + "{}", strings.Replace(valid, ".excalidraw", ".html", 1), strings.Replace(valid, "[]", "null", 1),
		strings.Replace(valid, "base_revision", "actor", 1), strings.Replace(valid, `"base_revision":0,`, "", 1),
		strings.Replace(valid, "a.excalidraw", "../a.excalidraw", 1),
	} {
		if res := save(server, body); res.Code != 400 {
			t.Fatalf("bad request status %d", res.Code)
		}
	}
	for _, restricted := range []bool{true, false} {
		call := toolapi.Invocation{Restricted: restricted, HasTool: func(string) bool { return restricted }, SessionID: "chat", Token: "test"}
		if _, failed := tool.Call(t.Context(), call); !failed {
			t.Fatal("unprivileged call")
		}
	}
}

func TestInvalidImagesDoNotAdvanceBase(t *testing.T) {
	tool, server := setup(t)
	scene := map[string]any{"type": "excalidraw", "elements": []any{}}
	args := map[string]any{"name": "images.excalidraw", "base_revision": 0, "scene": scene}
	call := toolapi.Invocation{SessionID: "chat", Token: "bound", HasTool: func(key string) bool { return key == "save_excalidraw" }, Arguments: args}
	initial, failed := tool.Call(t.Context(), call)
	var receipt api.Receipt
	if failed || json.Unmarshal([]byte(initial), &receipt) != nil || receipt.Revision != 1 {
		t.Fatal(initial)
	}
	args["artifact_id"], args["base_revision"] = receipt.ArtifactID, 1
	browserSave := func() *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		return save(server, string(body))
	}
	for _, files := range []any{
		[]any{}, map[string]any{"logo": nil}, map[string]any{"logo": map[string]string{}},
		map[string]any{"logo": map[string]string{"dataURL": "https://example.org/image"}},
		map[string]any{"logo": map[string]string{"dataurl": "data:image/png;base64,AA=="}},
	} {
		scene["files"] = files
		if msg, failed := tool.Call(t.Context(), call); !failed {
			t.Fatalf("tool accepted %v: %s", files, msg)
		}
		if resp := browserSave(); resp.Code != http.StatusBadRequest {
			t.Fatalf("browser response for %v: %d", files, resp.Code)
		}
	}
	scene["files"] = map[string]any{"logo": map[string]string{"dataURL": "data:image/png;base64,AA=="}}
	if resp := browserSave(); resp.Code != http.StatusOK || json.Unmarshal(resp.Body.Bytes(), &receipt) != nil || receipt.Revision != 2 {
		t.Fatalf("valid save at original base: %d %s", resp.Code, resp.Body)
	}
}
