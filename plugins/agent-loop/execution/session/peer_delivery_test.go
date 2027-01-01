package session

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

func TestPeerWithdrawalAndCancelStopOnlySelectedTurns(t *testing.T) {
	chat := newGateChat(true)
	defer chat.release()
	owner, id := startSteerConversation(t, chat)
	peer, _ := newSiblingController(t, owner)
	peer.RestoreQueuedTurns()
	waiting := queueBehindRunningTurn(t, owner, id, chat)
	if err := peer.RemoveQueued(id, "alice", waiting); err != nil {
		t.Fatal(err)
	}
	// A subscriber can have an empty local worker.
	peer.runtime.Acquire(id)
	if err := cancelFixtureTurn(t, peer, id, "alice", fixtureTurnID(t, peer, id)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "owner settled cancellation", owner.findQueue(id).Idle)
	rows, err := peer.Messages(id, "alice")
	if err != nil || len(rows) != 2 || rows[1].Status != messageapi.ConversationMessageStatusStopped || chat.count() != 1 {
		t.Fatalf("cancel: messages=%v calls=%v err=%v", rows, chat.snapshot(), err)
	}
	if total, _ := pendingTurnCount(t, owner, id); total != 0 {
		t.Fatalf("pending after cancellation: %d", total)
	}
}

// Hold the cancellation after it has selected an activation. A different
// turn and its own waiter must survive delivery of the stale request.
func TestPeerCancelCannotFollowNextActivation(t *testing.T) {
	chat := newRestoreChat(true)
	finish := sync.OnceFunc(func() { close(chat.release) })
	defer finish()
	owner, id := startSteerConversation(t, chat)
	peer, _ := newSiblingController(t, owner)
	peer.RestoreQueuedTurns()
	held, release := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	defer resume()
	if err := owner.db.Callback().Create().Before("gorm:begin_transaction").Register("test:delay_cancel", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*turnqueueschema.ChatQueueEdit); ok {
			close(held)
			<-release
		}
	}); err != nil {
		t.Fatal(err)
	}
	for _, prompt := range []string{"first", "next", "waiting"} {
		if _, err := owner.SendWithReferences(id, "alice", prompt, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "first prompt", func() bool { return len(chat.seen()) == 1 })
	done := make(chan error, 1)
	original := fixtureTurnID(t, owner, id)
	go func() { done <- cancelFixtureTurn(t, peer, id, "alice", original) }()
	select {
	case <-held:
	case <-time.After(5 * time.Second):
		t.Fatal("cancel was not forwarded")
	}
	chat.release <- struct{}{}
	waitFor(t, "next prompt", func() bool { return len(chat.seen()) == 2 })
	resume()
	if err := <-done; !isEditStatus(err, http.StatusServiceUnavailable) {
		t.Fatalf("stale cancellation result: %v", err)
	}
	queue := owner.findQueue(id)
	if queue.CancelRequested() || queue.Snapshot().Waiting != 1 {
		t.Fatal("late cancellation changed the next turn or removed its waiter")
	}
	finish()
	waitFor(t, "owner drained", queue.Idle)
	if !slices.Equal(chat.seen(), []string{"first", "next", "waiting"}) {
		t.Fatalf("prompts: %v", chat.seen())
	}
}

func TestPeerAdmissionRecoversLostAcknowledgement(t *testing.T) {
	chat := &steerChat{gateChat: newGateChat(true)}
	defer chat.release()
	owner := turnFixture(t, 3, t.TempDir())
	// GORM callbacks are shared by all controllers. Install the fault before
	// starting a turn, while no queue edit poller can be reading the registry.
	var lost atomic.Bool
	if err := owner.db.Callback().Query().After("gorm:query").Register("test:lost-admission-ack", func(tx *gorm.DB) {
		row, ok := tx.Statement.Dest.(*turnqueueschema.ChatQueueEdit)
		if ok && row.Taken && row.Done && row.ErrorCode == "" && lost.CompareAndSwap(false, true) {
			_ = tx.AddError(errors.New("lost acknowledgement"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	_, id := startSteerOn(t, owner, chat)
	peer, _ := newSiblingController(t, owner)
	peer.RestoreQueuedTurns()
	if _, err := owner.SendWithReferences(id, "alice", "one", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first prompt", chat.started)
	input := conversationopsapi.TurnInput{Text: "two", ClientMessageID: "same"}
	ack, err := peer.QueueTurn(id, "alice", input)
	if err != nil || !lost.Load() || ack.UserMsgID == "" || ack.Waiting != 1 {
		t.Fatalf("lost=%v ack=%+v err=%v", lost.Load(), ack, err)
	}
	again, err := owner.QueueTurn(id, "alice", input)
	if err != nil || again.UserMsgID != ack.UserMsgID {
		t.Fatalf("retry %+v %v", again, err)
	}
	chat.release()
	waitFor(t, "admitted turn drained", owner.findQueue(id).Idle)
}

func TestPeerSteerAfterLateAdmission(t *testing.T) {
	t.Run("already executed", func(t *testing.T) { checkPeerSteerAfterAdmission(t, false) })
	t.Run("withdrawn", func(t *testing.T) { checkPeerSteerAfterAdmission(t, true) })
}

func checkPeerSteerAfterAdmission(t *testing.T, withdraw bool) {
	t.Helper()
	chat := &steerChat{gateChat: newGateChat(true), status: gateway.SteerDelivered}
	defer chat.release()
	owner, id := startSteerConversation(t, chat)
	peer, _ := newSiblingController(t, owner)
	peer.RestoreQueuedTurns()
	held, release := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	resume := sync.OnceFunc(func() { close(release) })
	defer resume()
	if err := owner.db.Callback().Query().After("gorm:query").Register("test:delay_admission_ack", func(tx *gorm.DB) {
		row, ok := tx.Statement.Dest.(*turnqueueschema.ChatQueueEdit)
		if ok && row.Done && row.ErrorCode == "" && first.CompareAndSwap(false, true) {
			close(held)
			<-release
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.SendWithReferences(id, "alice", "one", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first prompt", chat.started)
	input := conversationopsapi.TurnInput{ClientMessageID: "inline", Text: "two"}
	type response struct {
		out turnqueue.SteerOutcome
		err error
	}
	done := make(chan response, 1)
	go func() {
		out, err := peer.SubmitSteer(t.Context(), id, "alice", input)
		done <- response{out, err}
	}()
	select {
	case <-held:
	case <-time.After(5 * time.Second):
		t.Fatal("missing admission acknowledgment")
	}
	queue := owner.findQueue(id)
	if withdraw {
		item := queue.View().Pending[0]
		if err := owner.RemoveQueued(id, "alice", item.ID); err != nil {
			t.Fatal(err)
		}
	}
	chat.release()
	waitFor(t, "worker drained", queue.Idle)
	resume()
	got := <-done
	if withdraw {
		if got.out != turnqueue.SteerOutcomeUnset || !isEditStatus(got.err, http.StatusNotFound) || chat.count() != 1 {
			t.Fatalf("withdrawn steer: %+v, calls=%v", got, chat.snapshot())
		}
		return
	}
	retry, err := peer.SubmitSteer(t.Context(), id, "alice", input)
	if got.err != nil || got.out != turnqueue.SteerOutcomeNext || retry != got.out || err != nil ||
		!slices.Equal(chat.snapshot(), []string{"one", "two"}) || len(chat.steered()) != 0 {
		t.Fatalf("steer: %+v retry=%q err=%v calls=%v", got, retry, err, chat.snapshot())
	}
}

// The inline input is already durable when the original worker retires.
// Neither a late admission reply nor a late edit may interrupt its successor.
func TestPeerSteerAcrossActivations(t *testing.T) {
	t.Run("after claim lookup", func(t *testing.T) { checkPeerSteerAcrossActivations(t, false) })
	t.Run("before claim lookup", func(t *testing.T) { checkPeerSteerAcrossActivations(t, true) })
}

func checkPeerSteerAcrossActivations(t *testing.T, delayAdmission bool) {
	t.Helper()
	chat := newRestoreChat(true)
	finish := sync.OnceFunc(func() { close(chat.release) })
	defer finish()
	owner, id := startSteerConversation(t, chat)
	peer, _ := newSiblingController(t, owner)
	peer.RestoreQueuedTurns()
	held, release := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	defer resume()
	pause := sync.OnceFunc(func() { close(held); <-release })
	var err error
	if delayAdmission {
		err = owner.db.Callback().Query().After("gorm:query").Register("test:delay_append_reply", func(tx *gorm.DB) {
			if edit, ok := tx.Statement.Dest.(*turnqueueschema.ChatQueueEdit); ok && edit.Done && edit.ErrorCode == "" {
				pause()
			}
		})
	} else {
		err = owner.db.Callback().Create().Before("gorm:begin_transaction").Register("test:delay_steer", func(tx *gorm.DB) {
			if edit, ok := tx.Statement.Dest.(*turnqueueschema.ChatQueueEdit); ok && edit.Action == int(turnqueue.EditSteer) {
				pause()
			}
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"one", "two"} {
		if _, err := owner.SendWithReferences(id, "alice", text, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "first prompt", func() bool { return len(chat.seen()) == 1 })
	input := conversationopsapi.TurnInput{ClientMessageID: "04035e27-66c2-4aef-b050-718f39711c81", Text: "three", Steer: true}
	type response struct {
		out turnqueue.SteerOutcome
		err error
	}
	done := make(chan response, 1)
	go func() {
		out, err := peer.SubmitSteer(t.Context(), id, "alice", input)
		done <- response{out, err}
	}()
	select {
	case <-held:
	case <-time.After(5 * time.Second):
		t.Fatal("inline input not admitted")
	}
	chat.release <- struct{}{}
	waitFor(t, "second prompt", func() bool { return len(chat.seen()) == 2 })
	resume()
	var got response
	select {
	case got = <-done:
	case <-time.After(6 * time.Second):
		t.Fatal("steer did not settle")
	}
	queue := owner.findQueue(id)
	view := queue.View()
	receipt, err := peer.MessageReceipt(t.Context(), id, "alice", input.ClientMessageID)
	if err != nil || receipt.State != conversationopsapi.ReceiptAccepted || queue.CancelRequested() ||
		len(view.Pending) != 1 || view.Pending[0].ID != receipt.UserMsgID {
		t.Errorf("receipt=%+v err=%v prompts=%v waiting=%v", receipt, err, chat.seen(), view.Pending)
	}
	finish()
	waitFor(t, "owner drained", queue.Idle)
	retry, err := peer.SubmitSteer(t.Context(), id, "alice", input)
	if got.err != nil || got.out != turnqueue.SteerOutcomeQueued || err != nil || retry != got.out ||
		!slices.Equal(chat.seen(), []string{"one", "two", "three"}) {
		t.Fatalf("steer=%q err=%v retry=%q err=%v prompts=%v", got.out, got.err, retry, err, chat.seen())
	}
}

func TestPeerAdmissionLosesReceiptRace(t *testing.T) {
	for _, text := range []string{"original", "different"} {
		t.Run(text, func(t *testing.T) { checkReceiptRace(t, text) })
	}
}
func checkReceiptRace(t *testing.T, text string) {
	chat := newGateChat(true)
	defer chat.release()
	owner, id := startSteerConversation(t, chat)
	peer, _ := newSiblingController(t, owner)
	peer.RestoreQueuedTurns()
	root := t.TempDir()
	bucketobjects, err := databasetest.NewBucket(root, 0)
	objects := blob.New(bucketobjects)
	if err != nil {
		t.Fatal(err)
	}
	owner.SetBlobStore(objects)
	peer.SetBlobStore(objects)
	input := conversationopsapi.TurnInput{ClientMessageID: "shared", Text: "original", Images: []blob.PromptImage{{Data: "YWJj", MimeType: "image/png", Name: "demo.png"}}}
	var winner string
	// Admit the owner's copy after the peer's final receipt check,
	// before its forwarded edit is visible to the worker.
	if err := owner.db.Callback().Create().Before("gorm:begin_transaction").Register("test:win_receipt", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*turnqueueschema.ChatQueueEdit); !ok {
			return
		}
		ack, err := owner.QueueTurn(id, "alice", input)
		if err != nil {
			t.Fatal(err)
		}
		winner = ack.UserMsgID
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.SendWithReferences(id, "alice", "running", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first prompt", chat.started)
	attempt := input
	attempt.Text = text
	ack, replay, err := peer.admitTurn(id, "alice", attempt)
	if text == input.Text {
		if err != nil || !replay || ack.UserMsgID != winner {
			t.Errorf("replay=%t ack=%+v winner=%s err=%v", replay, ack, winner, err)
		}
	} else if app, ok := errors.AsType[*apperr.Error](err); !ok || app.Status != http.StatusConflict || app.Code != apperr.RequestConflict || replay {
		t.Errorf("conflicting admission: replay=%t err=%v", replay, err)
	}
	chat.release()
	waitFor(t, "owner drained", owner.findQueue(id).Idle)
	for _, part := range []string{"blob", "meta.json"} {
		files, err := filepath.Glob(filepath.Join(root, "*", "*", part))
		if err != nil || len(files) != 1 {
			t.Fatalf("orphaned %s: %v, %v", part, files, err)
		}
	}
	if winner == "" || !slices.Equal(chat.snapshot(), []string{"running", input.Text}) {
		t.Fatalf("winner=%q prompts=%v", winner, chat.snapshot())
	}
}

func TestPeerAdmissionPreservesQueueFull(t *testing.T) {
	chat := newGateChat(true)
	defer chat.release()
	owner, id := startSteerConversation(t, chat)
	peer, _ := newSiblingController(t, owner)
	peer.RestoreQueuedTurns()
	first := queueBehindRunningTurn(t, owner, id, chat)
	const capacity = 16
	for i := 1; i < capacity; i++ {
		if _, err := owner.SendWithReferences(id, "alice", "waiting", nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	input := conversationopsapi.TurnInput{ClientMessageID: "full-queue", Text: "retry after withdrawal"}
	for _, service := range []*Service{owner, peer, peer} {
		_, err := service.QueueTurn(id, "alice", input)
		app, ok := errors.AsType[*apperr.Error](err)
		if !ok || app.Status != http.StatusConflict || app.Code != conversationcodes.ConversationQueueFull {
			t.Fatalf("peer=%t: %+v", service == peer, app)
		}
	}
	if total, active := pendingTurnCount(t, owner, id); total != capacity+1 || active != 1 {
		t.Fatalf("rejected admission changed queue: %d pending, %d active", total, active)
	}
	if err := owner.RemoveQueued(id, "alice", first); err != nil {
		t.Fatal(err)
	}
	if ack, err := peer.QueueTurn(id, "alice", input); err != nil || ack.Waiting != capacity {
		t.Fatalf("retry after withdrawal: %+v %v", ack, err)
	}
	if err := cancelFixtureTurn(t, owner, id, "alice", fixtureTurnID(t, owner, id)); err != nil {
		t.Fatal(err)
	}
	chat.release()
	waitFor(t, "queue drained", owner.findQueue(id).Idle)
}

func TestPeerEditsWhileWaitingForCapacity(t *testing.T) {
	for _, first := range []string{"reorder", "append", "remove", "cancel", "close"} {
		t.Run(first, func(t *testing.T) { checkPeerWaiting(t, first) })
	}
}

func singleSlotPeer(t *testing.T, initial *Service, chat conversationChatter) *Service {
	t.Helper()
	queues, err := turnqueue.OpenPendingStore(initial.db, func() int { return 1 })
	if err != nil {
		t.Fatal(err)
	}
	stores := sessiontest.Stores(initial.db, initial.repositories)
	stores.Queues = queues
	peer, _ := newSiblingWithStores(t, initial, stores)
	peer.SetChatterForTest(chat)
	return peer
}

func checkPeerWaiting(t *testing.T, first string) {
	chat := newGateChat(false)
	defer chat.release()
	initial, id := startSteerConversation(t, chat)
	owner, peer := singleSlotPeer(t, initial, chat), singleSlotPeer(t, initial, chat)
	holder := owner.runtime.PendingStore()
	if err := holder.Save("occupied", []turnqueue.PendingTurn{{ID: "other", Started: true, Payload: []byte(`{"ID":"other","Claim":"running"}`)}}); err != nil {
		t.Fatal(err)
	}
	submit := func(s *Service, text string) string {
		ack, err := s.QueueTurn(id, "alice", conversationopsapi.TurnInput{ClientMessageID: text, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return ack.UserMsgID
	}
	one, two := submit(owner, "one"), submit(owner, "two")
	peer.runtime.Acquire(id)
	var three string
	if first == "append" {
		three = submit(peer, "three")
	}
	if first == "reorder" || first == "cancel" || first == "close" {
		if err := peer.ReorderQueued(id, "alice", []string{two, one}); err != nil {
			t.Fatal(err)
		}
	}
	if first == "cancel" || first == "close" {
		checkWaitingStop(t, first, owner, peer, id, holder, chat, []string{two, one})
		return
	}
	if first == "reorder" {
		owner, peer = peer, owner
	}
	if err := peer.RemoveQueued(id, "alice", one); err != nil {
		t.Fatal(err)
	}
	if three == "" {
		three = submit(peer, "three")
	}
	if got := submit(peer, "three"); got != three {
		t.Fatalf("changed receipt %s", got)
	}
	rows, err := holder.ReadQueue(t.Context(), id, true)
	if err != nil || len(rows) != 2 || rows[0].ID != two || rows[1].ID != three || rows[0].Started {
		t.Fatalf("bad FIFO %+v %v", rows, err)
	}
	if err := holder.Save("occupied", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "both prompts", func() bool { return chat.count() == 2 })
	if got := chat.snapshot(); !slices.Equal(got, []string{"two", "three"}) {
		t.Fatalf("prompts %v", got)
	}
	waitFor(t, "workers drained", func() bool { return owner.findQueue(id).Idle() && peer.findQueue(id).Idle() })
}

func checkWaitingStop(t *testing.T, first string, owner, peer *Service, id string, holder *turnqueue.PendingStore, chat *gateChat, ordered []string) {
	t.Helper()
	var err error
	if first == "close" {
		_, err = owner.Close(t.Context(), id, "alice")
	} else {
		if err = cancelFixtureTurn(t, owner, id, "alice", ordered[0]); !isEditStatus(err, http.StatusConflict) {
			t.Fatalf("stop accepted a waiting turn: %v", err)
		}
		rows, readErr := holder.ReadQueue(t.Context(), id, false)
		if readErr != nil || len(rows) != 2 || rows[0].ID != ordered[0] || rows[1].ID != ordered[1] || rows[0].Started || rows[1].Started {
			t.Fatalf("stop changed waiting order: %+v %v", rows, readErr)
		}
		for _, turnID := range ordered {
			if err = owner.RemoveQueued(id, "alice", turnID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	if total, _ := pendingTurnCount(t, peer, id); total != 0 {
		t.Fatalf("stop left %d turns", total)
	}
	if err := holder.Save("occupied", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "workers drained", func() bool { return owner.findQueue(id).Idle() && peer.findQueue(id).Idle() })
	if chat.count() != 0 {
		t.Fatalf("unexpected prompts %v", chat.snapshot())
	}
}

func assertInlineObjects(t *testing.T, root string, want int) {
	t.Helper()
	for _, part := range []string{"blob", "meta.json"} {
		files, err := filepath.Glob(filepath.Join(root, "*", "*", part))
		if err != nil || len(files) != want {
			t.Errorf("%s count %d, want %d: %v", part, len(files), want, err)
		}
	}
}

func TestDiscardedInlineAttachments(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		chat := newGateChat(true)
		defer chat.release()
		s, id := startSteerConversation(t, chat)
		root := t.TempDir()
		bucketobjects, err := databasetest.NewBucket(root, 0)
		objects := blob.New(bucketobjects)
		if err != nil {
			t.Fatal(err)
		}
		s.SetBlobStore(objects)
		if _, err := s.SendWithReferences(id, "alice", "running", nil, nil); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "first prompt", chat.started)
		ack, err := s.QueueTurn(id, "alice", conversationopsapi.TurnInput{ClientMessageID: "wait", Text: "waiting", Images: []blob.PromptImage{{Data: "YWJj", MimeType: "image/png", Name: "demo.png"}}})
		if err != nil {
			t.Fatal(err)
		}
		assertInlineObjects(t, root, 1)
		if cancel {
			_, err = s.Close(t.Context(), id, "alice")
		} else {
			err = s.RemoveQueued(id, "alice", ack.UserMsgID)
		}
		if err != nil {
			t.Fatal(err)
		}
		chat.release()
		waitFor(t, "owner drained", s.findQueue(id).Idle)
		if _, err := s.Close(t.Context(), id, "alice"); err != nil {
			t.Fatal(err)
		}
		peer, _ := newSiblingController(t, s)
		peer.SetBlobStore(objects)
		assertInlineObjects(t, root, 0)
	}
}

func TestUndeliveredPeerEditReleasesInlineFiles(t *testing.T) {
	chat := newGateChat(true)
	defer chat.release()
	owner, id := startSteerConversation(t, chat)
	peer, _ := newSiblingController(t, owner)
	root := t.TempDir()
	bucketobjects, err := databasetest.NewBucket(root, 0)
	objects := blob.New(bucketobjects)
	if err != nil {
		t.Fatal(err)
	}
	peer.SetBlobStore(objects)
	if _, err := owner.SendWithReferences(id, "alice", "running", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first prompt", chat.started)
	owner.StopQueueEdits()
	input := conversationopsapi.TurnInput{ClientMessageID: "withdrawn", Text: "waiting", Images: []blob.PromptImage{{Data: "YWJj", MimeType: "image/png", Name: "demo.png"}}}
	if _, err := peer.QueueTurn(id, "alice", input); !errors.Is(err, turnqueue.ErrEditExpired) {
		t.Fatalf("expected confirmed withdrawal, got %v", err)
	}
	assertInlineObjects(t, root, 0)
	chat.release()
	waitFor(t, "owner drained", owner.findQueue(id).Idle)
}

func TestBusyPeerSeesNextModel(t *testing.T) {
	chat := newGateChat(true)
	defer chat.release()
	owner, id := startSteerConversation(t, chat)
	prepareConversationEfforts(t, owner)
	peer, _ := newSiblingController(t, owner)
	frames, stop, err := owner.Subscribe(id, "alice", -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if _, err := owner.SendWithReferences(id, "alice", "running", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first prompt", chat.started)
	if _, err := peer.SetCurrentModelRouteSettings(t.Context(), id, "alice", nil, new("aux"), new("ultra"), nil); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	var history, settings bool
	for !history || !settings {
		select {
		case frame, ok := <-frames:
			if !ok {
				t.Fatal("stream closed while busy")
			}
			if frame.Payload["busy"] == true {
				history = history || frame.Payload["historyChanged"] == true
				settings = settings || frame.Payload["sessionChanged"] == true
			}
		case <-deadline:
			t.Fatalf("missing update while busy: history=%v settings=%v", history, settings)
		}
	}
	chat.release()
	waitFor(t, "owner drained", owner.findQueue(id).Idle)
}

func TestPeerAppendDuringCancelledTakeover(t *testing.T) {
	checkCancelledTakeover(t, "append", []string{"next"})
}

func TestPeerEditDuringCancelledTakeover(t *testing.T) {
	t.Run("remove", func(t *testing.T) { checkCancelledTakeover(t, "remove", []string{"final"}) })
	t.Run("reorder", func(t *testing.T) { checkCancelledTakeover(t, "reorder", []string{"final", "later"}) })
}

func checkCancelledTakeover(t *testing.T, action string, want []string) {
	t.Helper()
	chat := newGateChat(false)
	defer chat.release()
	old, id := startSteerConversation(t, chat)
	peer := singleSlotPeer(t, old, chat)
	peer.RestoreQueuedTurns()
	store := peer.runtime.PendingStore()
	head := &conversationTurn{ID: "first", Claim: "original", Text: "cancelled", Preparing: true, CancelOnResume: true}
	payload, err := json.Marshal(head)
	if err != nil {
		t.Fatal(err)
	}
	rows := []turnqueue.PendingTurn{{ID: head.ID, Started: true, Payload: payload}}
	if action != "append" {
		for _, name := range []string{"later", "final"} {
			data, err := json.Marshal(conversationTurn{ID: name, Text: name, Claim: name, Preparing: true})
			if err != nil {
				t.Fatal(err)
			}
			rows = append(rows, turnqueue.PendingTurn{ID: name, Payload: data})
		}
	}
	if err := store.Save(id, rows); err != nil {
		t.Fatal(err)
	}
	if _, err := old.SaveUserMessage(id, conversationturn.UserTurn{ID: head.ID, Claim: head.Claim, Text: head.Text}, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	leaveAbandonedHead(t, old, id)
	if err := store.Save("occupied", []turnqueue.PendingTurn{{ID: "other", Started: true, Payload: []byte(`{"ID":"other","Claim":"running"}`)}}); err != nil {
		t.Fatal(err)
	}
	owner := singleSlotPeer(t, old, chat)
	owner.RestoreQueuedTurns()
	if total, active := pendingTurnCount(t, owner, id); total != len(rows) || active != 0 {
		t.Fatalf("expected all turns waiting on takeover, got %d active out of %d", active, total)
	}
	switch action {
	case "append":
		_, err = peer.QueueTurn(id, "alice", conversationopsapi.TurnInput{ClientMessageID: "next", Text: "next"})
	case "remove":
		err = peer.RemoveQueued(id, "alice", "later")
	case "reorder":
		err = peer.ReorderQueued(id, "alice", []string{head.ID, "final", "later"})
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save("occupied", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "workers drained", func() bool { return owner.findQueue(id).Idle() && peer.findQueue(id).Idle() })
	if got := chat.snapshot(); !slices.Equal(got, want) {
		t.Fatalf("prompts %v", got)
	}
}
