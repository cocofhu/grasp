package redis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	urlpkg "net/url"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func deltaNode(t *testing.T, db string) *Service {
	t.Helper()
	url := databasetest.RedisURL()
	if url == "" {
		t.Skip("set TEST_REDIS_URL or TEST_REDIS_ADDR to a dedicated Redis")
	}
	addr, err := urlpkg.Parse(url)
	if err != nil {
		t.Fatal(err)
	}
	addr.Path = "/" + db
	s, err := New(t.Context(), addr.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return s
}

func TestDeltaIsolationAndExpiry(t *testing.T) {
	a, b := deltaNode(t, "0"), deltaNode(t, "1")
	ctx := t.Context()
	for _, scope := range [][2]string{{"a:b", "c"}, {"a", "b:c"}, {"a", "c"}} {
		session, turn := scope[0], scope[1]
		if err := a.PutDelta(ctx, session, turn, 2, []byte("tail")); err == nil {
			t.Fatal("accepted a gap")
		}
		if err := a.PutDelta(ctx, session, turn, 1, []byte(session)); err != nil {
			t.Fatal(err)
		}
		ttl, err := a.client.TTL(ctx, a.deltaKey(session, turn)).Result()
		if err != nil || ttl <= 0 || ttl > 24*time.Hour {
			t.Fatalf("ttl %s, %v", ttl, err)
		}
		if _, err := b.ReadDeltas(ctx, session, turn, 1, 1); err == nil {
			t.Fatal("cross-installation read")
		}
	}
	raw, err := a.ReadDeltas(ctx, "a:b", "c", 1, 1)
	if err != nil || len(raw) != 1 || string(raw[0]) != "a:b" {
		t.Fatal("overlapping keys", err)
	}
}

func streamHead(claim string) []turnqueue.PendingTurn {
	return []turnqueue.PendingTurn{{ID: "turn", Started: true, Payload: fmt.Appendf(nil, "{\"ID\":\"turn\",\"Claim\":%q}", claim)}}
}

func claimStream(t *testing.T, p *turnqueue.PendingStore, session, claim, previous string) *turnqueue.Stream {
	t.Helper()
	if previous != "" {
		p.Expect(streamHead(previous))
	}
	if err := p.Save(session, streamHead(claim)); err != nil {
		t.Fatal(err)
	}
	s := turnqueue.NewStream(16)
	s.Bind(p, session)
	s.Session(turnqueue.EventTurnBegin, map[string]any{"userMsgId": "turn"}, turnqueue.KeepBegin)
	return s
}

func TestDeltaLeaseTransfer(t *testing.T) {

	a, b := deltaNode(t, "2"), deltaNode(t, "2")
	left, right := loadServices(t, config.DatabaseDriverPostgres, databasetest.PostgresDSN(t))
	p, q := left.WithDeltas(a).Fenced(), right.WithDeltas(b).Fenced()
	const session = "chat"
	ctx := t.Context()
	s := claimStream(t, p, session, "first", "")
	one := json.RawMessage("{\"turnSeq\":1,\"text\":\"identical\"}")
	two := json.RawMessage("{\"turnSeq\":2,\"text\":\"identical\"}")
	if s.PublishDelta("other", one, 1) || s.PublishDelta("turn", two, 2) || !s.PublishDelta("turn", one, 1) {
		t.Fatal("invalid first position")
	}
	cursor := s.LastSeq()
	if !s.PublishDelta("turn", one, 1) || cursor != s.LastSeq() {
		t.Fatal("duplicate advanced the journal")
	}
	if err := p.Relinquish(ctx, session, "first"); err != nil {
		t.Fatal(err)
	}
	replacement := claimStream(t, q, session, "second", "first")
	if s.PublishDelta("turn", two, 2) {
		t.Fatal("old owner acknowledged a new position")
	}
	position, prefix, err := replacement.TurnPrefix(ctx, "turn")
	if err != nil || position != 1 || len(prefix) != 1 || !bytes.Equal(prefix[0], one) {
		t.Fatalf("prefix=%s position=%d err=%v", prefix, position, err)
	}
	if !replacement.PublishDelta("turn", two, 2) {
		t.Fatal("missing suffix")
	}
	if err := s.CatchUp(ctx); err != nil {
		t.Fatal(err)
	}
	ch, unsubscribe := s.Subscribe(func() (map[string]any, bool) { return nil, true }, cursor)
	defer unsubscribe()
	<-ch
	if len(ch) != 1 {
		t.Fatalf("expected only the suffix, got %d frames", len(ch))
	}
	if ev := <-ch; ev.Position != 2 || !bytes.Equal(ev.Data, two) {
		t.Fatalf("wrong suffix %+v", ev)
	}
	if err := q.Save(session, nil); err != nil {
		t.Fatal(err)
	}
	replacement.Session(turnqueue.EventTurnDone, nil, turnqueue.KeepEnd)
}

func TestDeltaPublicationBarrier(t *testing.T) {
	node := deltaNode(t, "3")
	db, err := databasetest.OpenWithFiles(config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	p := turnqueue.NewPendingStore(db).WithDeltas(node).Fenced()
	s := claimStream(t, p, "session", "owner", "")
	ctx := t.Context()
	// Abort after Redis staging but before the reference can commit.
	var fault = true
	if err := db.Callback().Create().Before("gorm:create").Register("test:stage", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*turnqueueschema.ChatStreamFrame); ok && fault {
			fault = false
			_ = tx.AddError(errors.New("test rollback"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage("{\"turnSeq\":1,\"text\":\"private delta\"}")
	if s.PublishDelta("turn", raw, 1) || fault {
		t.Fatal("failed reference acknowledged")
	}
	if n, _, err := s.TurnPrefix(ctx, "turn"); err != nil || n != 0 {
		t.Fatalf("staged frame exposed %d %v", n, err)
	}
	if !s.PublishDelta("turn", raw, 1) || s.LastSeq() != 1 {
		t.Fatal("did not reconcile staged position")
	}
	var frames []turnqueueschema.ChatStreamFrame
	if err := db.Find(&frames).Error; err != nil || len(frames) != 2 {
		t.Fatal("unexpected SQL references", err)
	}
	for _, f := range frames {
		if bytes.Contains(f.Body, []byte("private delta")) {
			t.Fatal("SQL contains the temporary body")
		}
	}
	if err := node.client.HDel(ctx, node.deltaKey("session", "turn"), "1").Err(); err != nil {
		t.Fatal(err)
	}
	reader := turnqueue.NewStream(16)
	reader.Bind(p, "session")
	if reader.CatchUp(ctx) == nil || reader.LastSeq() != 0 {
		t.Fatal("viewer skipped unreadable frame")
	}
	if s.PublishDelta("turn", json.RawMessage("{\"turnSeq\":2}"), 2) || s.LastSeq() != 1 {
		t.Fatal("acknowledged across missing Redis prefix")
	}
}

// A reader may see several committed references at once, or only the
// terminal marker once SQL has compacted them. Both paths stop at the hole.
func TestDeltaBatchGapAndCompaction(t *testing.T) {

	a, b := deltaNode(t, "2"), deltaNode(t, "2")
	left, right := loadServices(t, config.DatabaseDriverPostgres, databasetest.PostgresDSN(t))
	p, q := left.WithDeltas(a).Fenced(), right.WithDeltas(b)
	const chat = "shared"
	ctx := t.Context()
	s := claimStream(t, p, chat, "owner", "")
	reader := turnqueue.NewStream(16)
	reader.Bind(q, chat)
	for n := 1; n <= 4; n++ {
		if !s.PublishDelta("turn", fmt.Appendf(nil, `{"turnSeq":%d}`, n), n) {
			t.Fatalf("publish %d", n)
		}
	}
	key := a.deltaKey(chat, "turn")
	missing, err := a.client.HGet(ctx, key, "3").Result()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.client.HDel(ctx, key, "3").Err(); err != nil {
		t.Fatal(err)
	}
	if reader.CatchUp(ctx) == nil || reader.LastSeq() != 2 {
		t.Fatalf("acknowledged past the hole or lost the prefix: %d", reader.LastSeq())
	}
	ch, stop := reader.Subscribe(func() (map[string]any, bool) { return nil, true }, reader.LastSeq())
	defer stop()
	<-ch
	if err := p.Save(chat, nil); err != nil {
		t.Fatal(err)
	}
	s.Session(turnqueue.EventTurnDone, nil, turnqueue.KeepEnd)
	if reader.CatchUp(ctx) == nil || reader.LastSeq() != 2 || len(ch) != 0 {
		t.Fatal("compaction skipped a missing delta")
	}
	if err := a.client.HSet(ctx, key, "3", missing).Err(); err != nil {
		t.Fatal(err)
	}
	if err := reader.CatchUp(ctx); err != nil || len(ch) != 3 {
		t.Fatalf("remaining frames %d, %v", len(ch), err)
	}
	for i := 3; i <= 4; i++ {
		if ev := <-ch; ev.Seq != i || ev.Position != i || !ev.Delta {
			t.Fatalf("position %d: %+v", i, ev)
		}
	}
	if end := <-ch; end.Event != turnqueue.EventTurnDone || end.Seq != 5 {
		t.Fatalf("invalid completion %+v", end)
	}
}
