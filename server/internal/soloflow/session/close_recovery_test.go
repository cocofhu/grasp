package session

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/models"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
	solo "github.com/cocofhu/grasp/internal/solo/api/storage"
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
	s, _, _, db := newSoloFixture(t, port, 1)
	opened, err := s.Create(ctx, "alice", SoloCreateInput{ProjectID: testProject(t, s, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	id := opened.ID
	waitFor(t, "worker ready", func() bool {
		row, err := s.Load(id)
		return err == nil && row.Status == models.SoloStatusRunning
	})
	stop := s.Close
	want := models.SoloStatusClosed
	if recoverOnStartup {
		stop = s.Stop
		want = models.SoloStatusStopped
	}
	if _, err := stop(ctx, id, "alice"); err == nil {
		t.Fatal("reported success after failed worker release")
	}
	pending := assertReleasePending(t, s, id)
	if recoverOnStartup {
		next := NewSoloService(db, s.sbx, s.agents, s.repositories)
		next.SetProjects(s.projects, s.env)
		next.RecoverSessions(ctx)
		next.RecoverSessions(ctx)
	} else if _, err := stop(ctx, id, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := stop(ctx, id, "alice"); err != nil {
		t.Fatal(err)
	}
	row, err := s.Load(id)
	if err != nil || row.Status != want || row.ToolToken != "" || row.Error != "" || row.CloseRequested || (row.ClosedAt != nil) != (want == models.SoloStatusClosed) {
		t.Fatalf("release did not settle: %v", err)
	}
	if err := s.finishStop(ctx, pending); err == nil {
		t.Fatal("stale retry accepted")
	}
	check(row.ChatID)
}

func assertReleasePending(t *testing.T, s *SoloService, id string) *soloapi.Session {
	t.Helper()
	pending, err := s.Load(id)
	if err != nil || pending.Status != models.SoloStatusStopping || pending.ToolToken != "" || pending.ClosedAt != nil || pending.Error == "" {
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

func TestOldCloseCannotStopResumedConversation(t *testing.T) {
	s, old := readySource(t)
	ctx := t.Context()
	if _, err := s.Stop(ctx, old.ID, old.UserID); err != nil {
		t.Fatal(err)
	}
	stopped, err := s.Load(old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resume(ctx, old.ID, old.UserID); err != nil {
		t.Fatal(err)
	}
	resumed, err := s.Load(old.ID)
	if err != nil || resumed.Status != old.Status || resumed.ChatID != old.ChatID || resumed.Restarts != old.Restarts || resumed.ToolToken == old.ToolToken {
		t.Fatalf("unexpected resume: %v", err)
	}
	closed := *old
	closed.ToolToken, closed.Status = "", models.SoloStatusClosed
	if changed, err := s.TransitionChat(ctx, old, &closed); err != nil || changed {
		t.Fatalf("old close won against new grant: %t %v", changed, err)
	}
	if err := s.deleteSessionRows(ctx, stopped); err == nil {
		t.Fatal("stale deletion released a resumed session")
	}
	if err := s.env.CloseChat(ctx, solo.BindingFor(old)); err != nil {
		t.Fatal(err)
	}
	fresh, err := s.Require(old.ID, old.UserID)
	if err != nil || fresh.ToolToken != resumed.ToolToken || fresh.Status != models.SoloStatusRunning {
		t.Fatalf("resumed worker lost its grant: %v", err)
	}
}

func TestDeletedSessionDoesNotReuseArtifactNamespace(t *testing.T) {
	s, source := readySource(t)
	ctx := t.Context()
	in := SoloCreateInput{ProjectID: source.ProjectID, RequestID: "first", AgentName: "agentA", Title: "original"}
	opened, err := s.Create(ctx, source.UserID, in)
	if err != nil {
		t.Fatal(err)
	}
	arts := artifact.New(s.db, 0).Store
	artifactID, err := arts.Save(opened.ID, "report", "text", "private")
	if err != nil || !arts.Owned(ctx, artifactID, source.UserID) {
		t.Fatalf("missing initial artifact: %v", err)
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
	if err != nil || fresh.ID == opened.ID || arts.Owned(ctx, artifactID, source.UserID) {
		t.Fatalf("old artifact was reauthorized: %v", err)
	}
}

func TestCleanupCompletesWhenResidentAlreadyGone(t *testing.T) {
	s, row := readySource(t)
	pending := *row
	pending.Status, pending.ToolToken, pending.CloseRequested = models.SoloStatusStopping, "", true
	if err := s.changeChat(t.Context(), row, &pending); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Delete(&models.Sandbox{}, row.SandboxID).Error; err != nil {
		t.Fatal(err)
	}
	s.RecoverSessions(t.Context())
	current, err := s.Load(row.ID)
	if err != nil || current.Status != models.SoloStatusClosed {
		t.Fatalf("release remained pending after guest deletion: %v", err)
	}
}
