package session

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/models"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestProjectRejectsUnsafeAdmissionBeforeGuestAllocation(t *testing.T) {
	s, _, _, db := newConversationFixture(t, 0, 3)
	projectID := testProject(t, s, nil)
	if _, err := s.Create(t.Context(), "alice", conversationopsapi.CreateInput{AgentName: "agentA"}); err == nil {
		t.Fatal("started without selecting a project")
	}
	s.projects = &partialSpace{Service: s.projects}
	source := &conversationschema.Conversation{ID: "source", ProjectID: "unrelated", UserID: "alice", AgentName: "agentA", Status: models.ConversationStatusRunning}
	if err := db.Create(source).Error; err != nil {
		t.Fatal(err)
	}
	for _, bad := range []conversationopsapi.CreateInput{
		{RequestID: " "},
		{RequestID: strings.Repeat("r", 129)},
		{ProjectID: "missing"},
		{SpaceID: "child"},
		{SourceSessionID: "missing"},
		{SourceSessionID: source.ID},
		{AgentName: "unknown"},
		{InitialConfigurationID: "unavailable"},
		{InitialModelID: "unavailable"},
		{ServiceTier: "unavailable"},
		{ReasoningEffort: "unavailable"},
	} {
		if bad.ProjectID == "" {
			bad.ProjectID = projectID
		}
		if bad.AgentName == "" {
			bad.AgentName = "agentA"
		}
		if _, err := s.Create(t.Context(), "alice", bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	s.SetProjects(nil, nil)
	if _, err := s.Create(t.Context(), "alice", conversationopsapi.CreateInput{AgentName: "agentA"}); err == nil {
		t.Fatal("started without a project")
	}
	if sessions, guests := counts(t, db); sessions != 1 || guests != 0 {
		t.Fatalf("rejected requests left %d sessions and %d guests", sessions, guests)
	}
}

func TestProjectMissingGuestDetachesOnlyItsOpenSessions(t *testing.T) {
	s, _, _, db := newConversationFixture(t, 0, 3)
	other := &sandboxschema.Sandbox{Name: "present", ProjectID: "other", ProjectOwner: "alice", Status: models.SandboxStatusRunning}
	if err := db.Create(other).Error; err != nil {
		t.Fatal(err)
	}
	missing := other.ID + 1
	for _, row := range []conversationschema.Conversation{
		{ID: "starting", SandboxID: missing, Status: models.ConversationStatusStarting},
		{ID: "running", SandboxID: missing, Status: models.ConversationStatusRunning},
		{ID: "closed", SandboxID: missing, Status: models.ConversationStatusClosed},
		{ID: "other", SandboxID: other.ID, Status: models.ConversationStatusRunning},
	} {
		row.UserID = "alice"
		row.AgentName = "agentA"
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	s.runtime.Acquire("running")
	s.ReconcileSandboxReferences()
	s.ReconcileSandboxReferences()
	for _, id := range []string{"starting", "running"} {
		row, err := s.Require(id, "alice")
		if err != nil || row.Status != models.ConversationStatusError || row.SandboxID != 0 || row.Error == "" {
			t.Fatalf("%s retained its missing guest: %+v %v", id, row, err)
		}
	}
	if row, err := s.Require("closed", "alice"); err != nil || row.Status != models.ConversationStatusClosed || row.Error != "" {
		t.Fatal("closed session was reopened")
	}
	if row, err := s.Require("other", "alice"); err != nil || row.Status != models.ConversationStatusRunning || row.SandboxID != other.ID {
		t.Fatal("unrelated session lost its resident")
	}
}

func TestProjectPauseNotificationsAndFailedRecovery(t *testing.T) {
	s, _, _, db := newConversationFixture(t, 0, 3)
	sb := sandboxschema.Sandbox{Name: "paused", ProjectOwner: "alice", ProjectID: "linked", Status: models.SandboxStatusRunning}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	row := conversationschema.Conversation{ID: "paused", AgentName: "agentA", UserID: "alice", SandboxID: sb.ID, ProjectID: "linked", Status: models.ConversationStatusRunning}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	ch, closeStream, err := s.Subscribe(row.ID, row.UserID, -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer closeStream()
	if e := <-ch; e.Event != turnqueue.EventQueueState {
		t.Fatal("missing status snapshot")
	}
	s.onSandboxPaused(sb.ID)
	s.onSandboxPaused(sb.ID)
	s.onSandboxRecovered(sb.ID)
	s.onSandboxRecovered(sb.ID)
	if len(ch) != 2 {
		t.Fatalf("got %d pause/resume events, want one of each", len(ch))
	}
	for range 2 {
		if e := <-ch; e.Event != string(ConversationEventStatus) || e.Payload["sandboxId"] != sb.ID {
			t.Fatalf("wrong event %+v", e)
		}
	}
	if err := db.Model(&row).Update("status", models.ConversationStatusStarting).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&sb).Updates(map[string]any{"status": models.SandboxStatusError, "error": "restore failed"}).Error; err != nil {
		t.Fatal(err)
	}
	s.onSandboxRecovered(sb.ID)
	if len(ch) != 1 {
		t.Fatalf("got %d failure notifications", len(ch))
	}
	if e := <-ch; e.Payload["status"] != string(models.ConversationStatusError) || e.Payload["error"] != "restore failed" {
		t.Fatalf("recovery advertised a failed guest as ready: %+v", e)
	}
}

func TestProjectTurnReceiptCannotBeReboundOrReadByAnotherOwner(t *testing.T) {
	s, source := readySource(t)
	s.SetChatterForTest(newRestoreChat(false))
	req := conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "review"}
	read := func(user string) (conversationopsapi.Receipt, error) {
		return s.MessageReceipt(t.Context(), source.ID, user, req.ClientMessageID)
	}
	if got, err := read(source.UserID); err != nil || got.State != conversationopsapi.ReceiptAbsent {
		t.Fatalf("unexpected receipt before submission: %+v %v", got, err)
	}
	turn, err := s.QueueTurn(source.ID, source.UserID, req)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn completion", s.findQueue(source.ID).Idle)
	if got, err := read(source.UserID); err != nil || got.State != conversationopsapi.ReceiptAccepted || got.UserMsgID != turn.UserMsgID {
		t.Fatalf("missing receipt: %+v %v", got, err)
	}
	if _, err := read("bob"); err == nil {
		t.Fatal("receipt disclosed to another account")
	}
	if again, err := s.QueueTurn(source.ID, source.UserID, req); err != nil || again.UserMsgID != turn.UserMsgID {
		t.Fatalf("retry created a new turn: %+v %v", again, err)
	}
	req.Text = "different"
	if _, err := s.QueueTurn(source.ID, source.UserID, req); err == nil {
		t.Fatal("receipt accepted another payload")
	}
	if msgs, err := s.Messages(source.ID, source.UserID); err != nil || len(msgs) != 2 {
		t.Fatalf("retried request wrote %d messages: %v", len(msgs), err)
	}
}
