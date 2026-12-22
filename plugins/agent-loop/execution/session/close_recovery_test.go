package session

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/plugintest"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestRetryReleaseOfRevokedChat(t *testing.T) {
	t.Run("manual", func(t *testing.T) { checkReleaseRetry(t, false) })
	t.Run("startup", func(t *testing.T) { checkReleaseRetry(t, true) })
}

// Replay the real HTTP release call through a bridge that fails exactly once.
func flakyReleaseBridge(t *testing.T) (int, func(string)) {
	t.Helper()
	guest, _ := fakeACPServer(t)
	t.Cleanup(guest.Close)
	var mu sync.Mutex
	var deletes []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			mu.Lock()
			deletes = append(deletes, r.URL.Path)
			count := len(deletes)
			mu.Unlock()
			if count == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
		}
		guest.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	return proxy.Listener.Addr().(*net.TCPAddr).Port, func(chatID string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if len(deletes) != 2 || deletes[0] != "/api/chat-bindings/"+chatID || deletes[1] != deletes[0] {
			t.Fatalf("expected one failed and one successful release of the same chat, saw %v", deletes)
		}
	}
}

func checkReleaseRetry(t *testing.T, recoverOnStartup bool) {
	t.Helper()
	ctx := t.Context()
	port, check := flakyReleaseBridge(t)
	s, _, _, db := newConversationFixture(t, port, 1)
	opened, err := s.Create(ctx, "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, s, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	id := opened.ID
	waitFor(t, "worker ready", func() bool {
		row, err := s.Load(id)
		return err == nil && row.Status == models.ConversationStatusRunning
	})
	if _, err := s.Close(ctx, id, "alice"); err == nil {
		t.Fatal("reported success after failed worker release")
	}
	pending := assertReleasePending(t, s, id)
	if recoverOnStartup {
		next := New(db, s.sbx, s.agents, s.repositories)
		next.SetProjects(s.projects, s.env)
		next.RecoverSessions(ctx)
		next.RecoverSessions(ctx)
	} else if _, err := s.Close(ctx, id, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Close(ctx, id, "alice"); err != nil {
		t.Fatal(err)
	}
	row, err := s.Load(id)
	if err != nil || row.Status != models.ConversationStatusClosed || row.ToolToken != "" || row.Error != "" || row.ClosedAt == nil {
		t.Fatalf("release did not settle: %v", err)
	}
	if err := s.finishClose(ctx, pending); err == nil {
		t.Fatal("stale retry accepted")
	}
	check(row.ChatID)
}

func assertReleasePending(t *testing.T, s *Service, id string) *conversationapi.Session {
	t.Helper()
	pending, err := s.Load(id)
	if err != nil || pending.Status != models.ConversationStatusClosing || pending.ToolToken != "" || pending.ClosedAt != nil || pending.Error == "" {
		t.Fatalf("cleanup was not retained and revoked: %v", err)
	}
	if err := s.Delete(t.Context(), id, "alice"); err == nil {
		t.Fatal("deleted pending cleanup")
	}
	if _, err := s.Restart(t.Context(), id, "alice"); err == nil {
		t.Fatal("allowed a replacement before worker release")
	}
	return pending
}

func TestOldCloseCannotReleaseRestartedConversation(t *testing.T) {
	s, old := readySource(t)
	ctx := t.Context()
	if _, err := s.Close(ctx, old.ID, old.UserID); err != nil {
		t.Fatal(err)
	}
	closedRow, err := s.Load(old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restart(ctx, old.ID, old.UserID); err != nil {
		t.Fatal(err)
	}
	restarted, err := s.Load(old.ID)
	if err != nil || restarted.Status != old.Status || restarted.ChatID == old.ChatID || restarted.Restarts != old.Restarts+1 || restarted.ToolToken == old.ToolToken {
		t.Fatalf("unexpected restart: %v", err)
	}
	closed := *old
	closed.ToolToken, closed.Status = "", models.ConversationStatusClosed
	if changed, err := s.TransitionChat(ctx, old, &closed); err != nil || changed {
		t.Fatalf("old close won against new grant: %t %v", changed, err)
	}
	if err := s.deleteSessionRows(ctx, closedRow); err == nil {
		t.Fatal("stale deletion released a restarted session")
	}
	if err := s.env.CloseChat(ctx, conversationrecords.BindingFor(old)); err != nil {
		t.Fatal(err)
	}
	fresh, err := s.Require(old.ID, old.UserID)
	if err != nil || fresh.ToolToken != restarted.ToolToken || fresh.Status != models.ConversationStatusRunning {
		t.Fatalf("restarted worker lost its grant: %v", err)
	}
}

func TestDeletedSessionDoesNotReuseArtifactNamespace(t *testing.T) {
	s, source := readySource(t)
	ctx := t.Context()
	in := conversationopsapi.CreateInput{ProjectID: source.ProjectID, RequestID: "first", AgentName: "agentA", Title: "original"}
	opened, err := s.Create(ctx, source.UserID, in)
	if err != nil {
		t.Fatal(err)
	}
	hasArtifact := func() bool { return false }
	if caps, enabled := artifactapi.Provider.Get(plugintest.Host(t, s.db)); enabled {
		artifactID, err := caps.Service.Save(ctx, opened.ID, "report", "text", "private")
		hasArtifact = func() bool { return caps.Service.Owned(ctx, artifactID, source.UserID) }
		if err != nil || !hasArtifact() {
			t.Fatalf("missing initial artifact: %v", err)
		}
	}
	if _, err := s.Close(ctx, opened.ID, source.UserID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, opened.ID, source.UserID); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"original", "new"} {
		in.Title = title
		_, err := s.Create(ctx, source.UserID, in)
		var failure *apperr.Error
		if !errors.As(err, &failure) || failure.Code != apperr.RequestConflict {
			t.Fatalf("reused key for %s: %v", title, err)
		}
	}
	in.RequestID = "second"
	fresh, err := s.Create(ctx, source.UserID, in)
	if err != nil || fresh.ID == opened.ID || hasArtifact() {
		t.Fatalf("old artifact was reauthorized: %v", err)
	}
}

func TestCleanupCompletesWhenResidentAlreadyGone(t *testing.T) {
	s, row := readySource(t)
	pending := *row
	pending.Status, pending.ToolToken = models.ConversationStatusClosing, ""
	if err := s.changeChat(t.Context(), row, &pending); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Delete(&sandboxschema.Sandbox{}, row.SandboxID).Error; err != nil {
		t.Fatal(err)
	}
	s.RecoverSessions(t.Context())
	current, err := s.Load(row.ID)
	if err != nil || current.Status != models.ConversationStatusClosed {
		t.Fatalf("release remained pending after guest deletion: %v", err)
	}
}
