package handlers_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	storageconfig "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

const (
	chatID   = "acceptance"
	chatUser = "anonymous"
	// The submitting child and the retrying parent must use the same ID.
	clientMessageID = "00000000-0000-4000-8000-000000000001"
	chatText        = "synthetic prompt"
)

func openChatDB(t *testing.T, dsn, root string) *gorm.DB {
	t.Helper()
	db, err := databasetest.OpenWithFiles(storageconfig.DatabaseConfig{Driver: storageconfig.DatabaseDriverPostgres, DSN: dsn}, root)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(db); err != nil {
			t.Error(err)
		}
		// Closing a pool can leave an in-flight transaction on a checked
		// out connection. Let it finish before dropping the test schema.
		sandboxtest.WaitFor(t, "replica connections released", func() bool { return pool.Stats().InUse == 0 })
	})
	return db
}

func seedChat(t *testing.T, db *gorm.DB) {
	t.Helper()
	sb := sandboxschema.Sandbox{Name: sandboxtest.LocalID(chatID), ProjectID: "project", ProjectOwner: chatUser, SupportsACP: true, Status: sandboxstate.SandboxStatusRunning}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{chatID, "sibling"} {
		if err := db.Create(&conversationschema.Conversation{
			ID: id, UserID: chatUser, ChatID: id, ProjectID: sb.ProjectID, SpaceID: "root",
			SandboxID: sb.ID, Status: sessionstate.Running,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
}

// Use the real HTTP handler, queue, execution claim and records service.
// Only the resident and the agent are local fixtures.
func chatReplica(t *testing.T, db *gorm.DB, chat sessiontest.Chatter, wake turnqueue.Wakeups) *sessionapp.Service {
	t.Helper()
	fg := sandboxtest.New(t)
	fg.Seed(sandboxtest.LocalID(chatID))
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{Executor: fg.Commands.Run, InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	agents := agentcatalogtest.New(t.TempDir())
	sb := resident.New(sandboxtest.ResidentStores(db), mgr, nil, resident.Options{
		BridgeReady: func(context.Context, *gateway.Sandbox) error { return nil },
	}, ledgertest.Writer(db))
	stores := sessiontest.Stores(db, nil)
	// Admission fault injection only implements Wakeups. Redis also stores turn deltas.
	deltas, _ := wake.(turnqueue.DeltaStore)
	stores.Queues = stores.Queues.WithWakeups(wake).WithDeltas(deltas)
	svc := sessionapp.Open(stores, sb, agents, sessiontest.Backend{Chat: chat})
	t.Cleanup(svc.StopQueueEdits)
	return svc
}

func postChat(t *testing.T, svc *sessionapp.Service, session, request string) string {
	t.Helper()
	router := gin.New()
	h := &handlers.Handlers{Conversation: svc}
	router.POST("/api/conversations/:id/turns", h.StartConversationTurn)
	server := httptest.NewServer(router)
	defer server.Close()
	body, err := json.Marshal(conversationopsapi.TurnInput{ClientMessageID: request, Text: chatText})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.Client().Post(server.URL+"/api/conversations/"+session+"/turns", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("close chat response: %v", err)
		}
	}()
	var ack conversationopsapi.TurnWaiting
	if err := json.NewDecoder(resp.Body).Decode(&ack); err != nil || resp.StatusCode != http.StatusAccepted || uuid.Validate(ack.UserMsgID) != nil {
		t.Fatalf("HTTP %d, receipt %+v, err=%v", resp.StatusCode, ack, err)
	}
	return ack.UserMsgID
}

func checkAdmissionRows(t *testing.T, db *gorm.DB, session, request, turn string, accepted, waiting int64) {
	t.Helper()
	check := func(query *gorm.DB, want int64) {
		t.Helper()
		var count int64
		if err := query.Count(&count).Error; err != nil || count != want {
			t.Fatalf("%s: %d rows, want %d, error=%v", query.Statement.Table, count, want, err)
		}
	}
	check(db.Model(&turnqueueschema.ChatReceipt{}).Where("session_id = ? AND request_id = ? AND turn_id = ?", session, request, turn), accepted)
	check(db.Model(&turnqueueschema.ChatPendingTurn{}).Where("session_id = ? AND id = ? AND started = ?", session, turn, false), waiting)
	check(db.Model(&conversationschema.ConversationMessage{}).Where("session_id = ? AND id = ? AND role = ?", session, turn, message.ConversationMessageRoleUser), accepted)
}

func waitChatIdle(t *testing.T, svc *sessionapp.Service, db *gorm.DB, session string) {
	t.Helper()
	sandboxtest.WaitFor(t, "committed chat queue drained", func() bool {
		pending, err := turnqueue.NewPendingStore(db).HasPending(session)
		return err == nil && !pending && svc.ActiveCount() == 0
	})
}

// The worker writes its final stream event after it retires the queue
// head. Keep both test pools open through that last transaction.
func waitChatDone(t *testing.T, svc *sessionapp.Service, db *gorm.DB, session string) {
	t.Helper()
	waitChatIdle(t, svc, db, session)
	sandboxtest.WaitFor(t, "terminal chat event committed", func() bool {
		var count int64
		err := db.Model(&turnqueueschema.ChatStreamFrame{}).
			Where("session_id = ? AND kind = ?", session, turnqueue.KeepEnd).Count(&count).Error
		return err == nil && count == 1
	})
}

func TestPostgresWaitingAdmission(t *testing.T) {
	dsn, root := databasetest.PostgresDSN(t), t.TempDir()
	db := openChatDB(t, dsn, root)
	seedChat(t, db)
	// A matching key from a different tenant must neither satisfy this
	// request nor prevent the local receipt from being committed.
	if err := db.Exec("INSERT INTO chat_receipts (tenant_id,session_id,request_id,turn_id,digest,steer_outcome) VALUES (?,?,?,?,?,?)",
		"other", chatID, clientMessageID, "foreign", "other-digest", "").Error; err != nil {
		t.Fatal(err)
	}
	chat := sandboxtest.NewRestoreChat(true)
	owner := chatReplica(t, db, chat, nil)
	peerDB := openChatDB(t, dsn, root)
	peer := chatReplica(t, peerDB, chat, nil)
	first := postChat(t, owner, chatID, uuid.NewString())
	drain := sync.OnceFunc(func() { close(chat.Release); waitChatDone(t, owner, db, chatID) })
	defer drain()
	sandboxtest.WaitFor(t, "first prompt blocked", func() bool { return len(chat.Seen()) == 1 })
	second := postChat(t, owner, chatID, clientMessageID)
	if second == first || postChat(t, peer, chatID, clientMessageID) != second {
		t.Fatal("request identities collapsed or retry changed the turn")
	}
	checkAdmissionRows(t, peerDB, chatID, clientMessageID, second, 1, 1)
	var draft conversationschema.ConversationMessage
	if err := peerDB.Where("session_id = ? AND id = ?", chatID, second).Take(&draft).Error; err != nil ||
		draft.Content != chatText || draft.Status != message.ConversationMessageStatusQueued {
		t.Fatalf("waiting message: %+v, %v", draft, err)
	}
	msgs, err := peer.Messages(chatID, chatUser)
	if err != nil || len(msgs) != 1 || msgs[0].ID != first || len(chat.Seen()) != 1 {
		t.Fatalf("waiting input reached transcript or agent: %v %v %v", msgs, chat.Seen(), err)
	}
	history, err := peer.HistoryPreamble(t.Context(), chatID, "", "", 10)
	if err != nil || history.Total != 1 || len(history.Recent) != 1 || history.Recent[0].ID != first {
		t.Fatalf("waiting input reached history: %+v, %v", history, err)
	}
	removeKey := uuid.NewString()
	removed := postChat(t, peer, chatID, removeKey)
	checkAdmissionRows(t, db, chatID, removeKey, removed, 1, 1)
	if err := peer.ReorderQueued(chatID, chatUser, []string{removed, second}); err != nil {
		t.Fatal(err)
	}
	if err := peer.RemoveQueued(chatID, chatUser, removed); err != nil {
		t.Fatal(err)
	}
	var remaining int64
	if err := db.Model(&conversationschema.ConversationMessage{}).Where("session_id = ? AND id = ?", chatID, removed).
		Count(&remaining).Error; err != nil || remaining != 0 {
		t.Fatalf("withdrawn message: %d rows, %v", remaining, err)
	}
	if postChat(t, peer, chatID, removeKey) != removed {
		t.Fatal("withdrawn request was admitted again")
	}
	states, err := peer.TurnStates(t.Context(), chatID, chatUser, []string{first, second, removed})
	if err != nil || states[first] != conversationapi.TurnActive || states[second] != conversationapi.TurnQueued || states[removed] != conversationapi.TurnAbsent {
		t.Fatalf("states after edit: %v, %v", states, err)
	}
	drain()
	checkAdmissionRows(t, db, chatID, clientMessageID, second, 1, 0)
	msgs, err = peer.Messages(chatID, chatUser)
	if err != nil || len(msgs) != 4 || msgs[0].ID != first || msgs[1].TurnID != first || msgs[2].ID != second || msgs[3].TurnID != second || !slices.Equal(chat.Seen(), []string{chatText, chatText}) {
		t.Fatalf("unexpected delivery: %v %v %v", msgs, chat.Seen(), err)
	}
	if other := postChat(t, peer, "sibling", clientMessageID); other == second {
		t.Fatal("receipt escaped its conversation")
	}
	waitChatDone(t, peer, peerDB, "sibling")
	if len(chat.Seen()) != 3 {
		t.Fatal("sibling did not dispatch exactly once")
	}
}

const (
	beforeCommit = "before-commit"
	afterCommit  = "after-commit-before-reply"
	afterReply   = "after-202-before-dispatch"
)

type admissionWake struct{}

func (admissionWake) Watch(string) (<-chan struct{}, func()) {
	return nil, func() {}
}

func (admissionWake) NotifyPeers(string) {}

func (admissionWake) Notify(id string) {
	if id == chatID {
		haltReplica(afterCommit)
	}
}

// The parent kills the entire HTTP process, including the pool and pump.
// No deferred rollback, cancellation or graceful lease release can run.
func haltReplica(marker string) {
	fmt.Println("halt-replica", marker)
	select {}
}

func runAdmissionReplica(t *testing.T, window string) {
	db := openChatDB(t, os.Getenv("GRASP_TEST_ADMISSION_DB"), os.Getenv("GRASP_TEST_ADMISSION_FILES"))
	activating := make(chan string, 1)
	var wake turnqueue.Wakeups
	switch window {
	case beforeCommit:
		if err := db.Callback().Create().After("gorm:create").Register("test:before_commit", func(tx *gorm.DB) {
			rows, ok := tx.Statement.Dest.(*[]turnqueueschema.ChatPendingTurn)
			if !ok || tx.Error != nil || tx.RowsAffected != 1 || len(*rows) != 1 {
				return
			}
			// The insert is visible on this connection but has not committed.
			id := (*rows)[0].ID
			checkAdmissionRows(t, tx.Session(&gorm.Session{NewDB: true}), chatID, clientMessageID, id, 1, 1)
			haltReplica(beforeCommit + " " + id)
		}); err != nil {
			t.Fatal(err)
		}
	case afterCommit:
		// Queue notification runs after commit and before starting the pump.
		wake = admissionWake{}
	case afterReply:
		if err := db.Callback().Update().Before("gorm:update").Register("test:hold_activation", func(tx *gorm.DB) {
			if row, ok := tx.Statement.Dest.(*turnqueueschema.ChatPendingTurn); ok && row.Started {
				activating <- row.ID
				select {}
			}
		}); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal(window)
	}
	chat := sandboxtest.NewRestoreChat(true)
	svc := chatReplica(t, db, chat, wake)
	ack := postChat(t, svc, chatID, clientMessageID)
	if window != afterReply || <-activating != ack || len(chat.Seen()) != 0 {
		t.Fatal("unexpected reply or early dispatch")
	}
	haltReplica(afterReply + " " + ack)
}

func killAdmissionReplica(t *testing.T, dsn, root, window string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPostgresAdmissionInterruptions$", "-test.v")
	cmd.Env = append(os.Environ(), "GRASP_TEST_ADMISSION_WINDOW="+window, "GRASP_TEST_ADMISSION_DB="+dsn, "GRASP_TEST_ADMISSION_FILES="+root, "TMPDIR="+t.TempDir())
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		line := lines.Text()
		if marker, ok := strings.CutPrefix(line, "halt-replica "); ok {
			if err := cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err == nil || ctx.Err() != nil {
				t.Fatalf("replica not killed at %s", window)
			}
			phase, id, _ := strings.Cut(marker, " ")
			if phase != window || (window != afterCommit && uuid.Validate(id) != nil) {
				t.Fatalf("unexpected marker %s", marker)
			}
			return id
		}
		log.WriteString(line + "\n")
	}
	err = cmd.Wait()
	t.Fatalf("replica stopped before %s: %v\n%s%s", window, err, log.String(), diagnostics.String())
	return ""
}

// Check the durable state before the peer can change it. Only the first
// interruption window should have rolled back all three writes.
func checkInterruptedAdmission(t *testing.T, db *gorm.DB, window, id string) string {
	t.Helper()
	saved, err := turnqueue.NewPendingStore(db).Receipt(t.Context(), chatID, clientMessageID, "")
	if err != nil {
		t.Fatal(err)
	}
	if window == beforeCommit {
		if saved != "" {
			t.Fatal("uncommitted receipt survived")
		}
		checkAdmissionRows(t, db, chatID, clientMessageID, id, 0, 0)
		return ""
	}
	if saved == "" || (id != "" && id != saved) {
		t.Fatalf("lost receipt: %q %q", id, saved)
	}
	checkAdmissionRows(t, db, chatID, clientMessageID, saved, 1, 1)
	return saved
}

func replayInterruptedAdmission(t *testing.T, peer *sessionapp.Service, db *gorm.DB, saved, id string) string {
	t.Helper()
	ack := postChat(t, peer, chatID, clientMessageID)
	if saved != "" && ack != saved {
		t.Fatalf("retry changed committed ID from %q to %q", saved, ack)
	}
	if saved == "" && ack == id {
		t.Fatal("retry reused a rolled back turn ID")
	}
	waitChatDone(t, peer, db, chatID)
	if postChat(t, peer, chatID, clientMessageID) != ack {
		t.Fatal("changed turn on replay")
	}
	peer.RestoreQueuedTurns()
	waitChatDone(t, peer, db, chatID)
	return ack
}

func checkRecoveredTurn(t *testing.T, peer *sessionapp.Service, db *gorm.DB, ack string, calls []string) {
	t.Helper()
	checkAdmissionRows(t, db, chatID, clientMessageID, ack, 1, 0)
	var users int64
	if err := db.Model(&conversationschema.ConversationMessage{}).Where("session_id = ? AND role = ?", chatID, message.ConversationMessageRoleUser).
		Count(&users).Error; err != nil || users != 1 {
		t.Fatalf("user rows after recovery and retry: %d, %v", users, err)
	}
	msgs, err := peer.Messages(chatID, chatUser)
	if err != nil || len(msgs) != 2 || msgs[0].ID != ack || msgs[1].TurnID != ack || msgs[1].Status != message.ConversationMessageStatusOK {
		t.Fatalf("unexpected takeover: %v %v", msgs, err)
	}
	if !slices.Equal(calls, []string{chatText}) {
		t.Fatalf("expected one dispatch after recovery and replay, got %q", calls)
	}
}

func TestPostgresAdmissionInterruptions(t *testing.T) {
	if window := os.Getenv("GRASP_TEST_ADMISSION_WINDOW"); window != "" {
		runAdmissionReplica(t, window)
		return
	}
	for _, window := range []string{beforeCommit, afterCommit, afterReply} {
		t.Run(window, func(t *testing.T) {
			dsn, root := databasetest.PostgresDSN(t), t.TempDir()
			db := openChatDB(t, dsn, root)
			seedChat(t, db)
			chat := sandboxtest.NewRestoreChat(false)
			peer := chatReplica(t, db, chat, nil)
			peer.RestoreQueuedTurns()
			id := killAdmissionReplica(t, dsn, root, window)
			saved := checkInterruptedAdmission(t, db, window, id)

			// Restore first so retrying cannot mask a failed takeover.
			peer.RestoreQueuedTurns()
			waitChatIdle(t, peer, db, chatID)
			wantCalls := 1
			if window == beforeCommit {
				wantCalls = 0
			}
			before := chat.Seen()
			if len(before) != wantCalls {
				t.Fatalf("before retry: %q", before)
			}
			ack := replayInterruptedAdmission(t, peer, db, saved, id)
			calls := chat.Seen()
			checkRecoveredTurn(t, peer, db, ack, calls)
			t.Logf("committed before kill=%t dispatches before retry=%d total dispatches=%d", saved != "", len(before), len(calls))
		})
	}
}
