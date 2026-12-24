package session

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// The real handoff transaction has committed but the initial worker has not
// started. Damage the shared object itself without touching its SQL reference.
func checkTruncatedHandoff(t *testing.T, s *Service, user conversationschema.ConversationMessage, owner string) {
	t.Helper()
	store := s.runtime.PendingStore()
	rows, err := store.ReadQueue(t.Context(), user.SessionID, true)
	if err != nil || len(rows) != 1 {
		t.Fatalf("waiting handoff missing: %v", err)
	}
	payload := rows[0].Payload
	var turn conversationTurn
	if err := json.Unmarshal(payload, &turn); err != nil {
		t.Fatal(err)
	}
	var dbPath string
	if err := s.db.Raw("SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&dbPath).Error; err != nil {
		t.Fatal(err)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(payload))
	path := filepath.Join(filepath.Dir(dbPath), "payloads", "sha256", sum[:2], sum)
	if err := os.Truncate(path, 9); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s.RecoverSessions(t.Context())
	}
	if !s.runtime.Deferred(user.SessionID) || s.findQueue(user.SessionID) != nil {
		t.Fatal("corrupt handoff did not stay deferred")
	}
	waiting, err := store.ReadQueue(t.Context(), user.SessionID, false)
	if err != nil || len(waiting) != 1 || waiting[0].ID != user.ID || waiting[0].Started {
		t.Fatalf("corrupt handoff was removed or activated: %v %v", waiting, err)
	}
	msgs, err := s.Messages(user.SessionID, owner)
	if err != nil || len(msgs) != 1 || msgs[0].Status != user.Status {
		t.Fatalf("recovery changed the transcript: %+v %v", msgs, err)
	}
	receipt, err := s.MessageReceipt(t.Context(), user.SessionID, owner, turn.ClientMessageID)
	if err != nil || receipt.State != conversationopsapi.ReceiptAccepted || receipt.UserMsgID != user.ID {
		t.Fatalf("corrupt handoff receipt changed: %+v %v", receipt, err)
	}
	if err := os.WriteFile(path, payload, 0600); err != nil {
		t.Fatal(err)
	}
}
