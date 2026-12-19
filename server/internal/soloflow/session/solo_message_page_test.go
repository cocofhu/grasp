package session

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

func ids(rows []models.SoloMessage) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func TestSoloMessagePageWalksBackByTurn(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, _, _, db := newSoloFixture(t, port, 3)
	solo.SetChatterForTest(newGateChat(false))
	view, err := solo.Create(context.Background(), "alice", SoloCreateInput{ProjectID: testProject(t, solo, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = solo.Close(context.Background(), view.ID, "alice") }()
	at := time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
	// u1 a1 u2 a2 u3 a3 s4: three turns and a system row.
	u, a := models.SoloMessageRoleUser, models.SoloMessageRoleAssistant
	for i, role := range []models.SoloMessageRole{u, a, u, a, u, a, models.SoloMessageRoleSystem} {
		row := models.SoloMessage{ID: fmt.Sprintf("m%d", i), SessionID: view.ID, Role: role, Content: string(role), CreatedAt: at.Add(time.Duration(i) * time.Minute)}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}

	latest, err := solo.MessagePage(view.ID, "alice", "", 4)
	if err != nil || !latest.HasMore || fmt.Sprint(ids(latest.Messages)) != "[m4 m5 m6]" {
		t.Fatalf("latest page = %v more=%v err=%v (a page must not open on a reply)", ids(latest.Messages), latest.HasMore, err)
	}
	older, err := solo.MessagePage(view.ID, "alice", "m4", 4)
	if err != nil || older.HasMore || fmt.Sprint(ids(older.Messages)) != "[m0 m1 m2 m3]" {
		t.Fatalf("older page = %v more=%v err=%v", ids(older.Messages), older.HasMore, err)
	}
	all, err := solo.MessagePage(view.ID, "alice", "", 100)
	if err != nil || all.HasMore || len(all.Messages) != 7 {
		t.Fatalf("whole history = %v more=%v err=%v", ids(all.Messages), all.HasMore, err)
	}
	tiny, err := solo.MessagePage(view.ID, "alice", "", 0)
	if err != nil || !tiny.HasMore || fmt.Sprint(ids(tiny.Messages)) != "[m6]" {
		t.Fatalf("limit clamps to 2, then the reply moves to the older page: %v", ids(tiny.Messages))
	}
	rest, err := solo.MessagePage(view.ID, "alice", "m6", 2)
	if err != nil || fmt.Sprint(ids(rest.Messages)) != "[m4 m5]" {
		t.Fatalf("the moved reply opens the older page with its user message: %v", ids(rest.Messages))
	}
	unknown, err := solo.MessagePage(view.ID, "alice", "gone", 4)
	if err != nil || unknown.HasMore || len(unknown.Messages) != 0 {
		t.Fatalf("unknown cursor = %+v err=%v", unknown, err)
	}
	if _, err := solo.MessagePage(view.ID, "mallory", "", 4); err == nil {
		t.Fatal("another user read the history")
	}
}

func TestSoloSavedRepliesFoldOnRead(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, _, _, db := newSoloFixture(t, port, 3)
	solo.SetChatterForTest(newGateChat(false))
	view, err := solo.Create(context.Background(), "alice", SoloCreateInput{ProjectID: testProject(t, solo, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = solo.Close(context.Background(), view.ID, "alice") }()
	// Legacy replies may already have been clipped to this many saved frames.
	const soloLegacyEventCap = 6000
	legacy := make([]json.RawMessage, 0, soloLegacyEventCap)
	for len(legacy) < soloLegacyEventCap {
		legacy = append(legacy, soloChunk("g1", "agent_thought_chunk", "."))
	}
	short := []json.RawMessage{soloChunk("g2", "agent_message_chunk", "Hel"), soloChunk("g2", "agent_message_chunk", "lo")}
	at := time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
	for i, events := range [][]json.RawMessage{legacy, short} {
		row := models.SoloMessage{ID: fmt.Sprintf("r%d", i), SessionID: view.ID, Role: models.SoloMessageRoleAssistant, Content: "done", Events: events, CreatedAt: at.Add(time.Duration(i) * time.Minute)}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	rows, err := solo.Messages(view.ID, "alice")
	if err != nil || len(rows) != 2 {
		t.Fatalf("messages = %d err=%v", len(rows), err)
	}
	if !rows[0].EventsTruncated || len(rows[0].Events) != 1 || rows[1].EventsTruncated || len(rows[1].Events) != 1 {
		t.Fatalf("folded = %v/%d, %v/%d", rows[0].EventsTruncated, len(rows[0].Events), rows[1].EventsTruncated, len(rows[1].Events))
	}
	if got := soloReplyOf(rows[1].Events).Text(); got != "Hello" {
		t.Fatalf("folded text = %q", got)
	}
	page, err := solo.MessagePage(view.ID, "alice", "", 10)
	if err != nil || !page.Messages[0].EventsTruncated || len(page.Messages[0].Events) != 1 {
		t.Fatalf("page does not fold: %+v err=%v", page.Messages[0].EventsTruncated, err)
	}
}
