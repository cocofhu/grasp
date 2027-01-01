package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	pluginStorage "github.com/cocofhu/grasp/plugins/storage"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

const drillSession = "recover-session"
const drillArchive = "project/generation/restore"

type recoveryPoint struct {
	Tenant     string
	Attachment blob.Ref
}

// The driver runs each stage in a new OS process. Neither the promoted
// primary nor the restored database can rely on the previous node's RAM.
func TestPostgresPromotion(t *testing.T) {
	phase := os.Getenv("GRASP_DRILL_STAGE")
	if phase == "" {
		t.Skip("run scripts/check-postgres-ha.py")
	}
	root := os.Getenv("GRASP_DRILL_DIR")
	var point recoveryPoint
	state := filepath.Join(root, "checkpoint.json")
	if phase != "commit" {
		data, err := os.ReadFile(state)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &point); err != nil || point.Tenant == "" {
			t.Fatal("missing recovery point")
		}
	}
	cfg := &config.Config{}
	cfg.Database = config.DatabaseConfig{
		Driver: config.DatabaseDriverPostgres, DSN: os.Getenv("GRASP_DRILL_DATABASE"), TenantID: point.Tenant,
	}
	cfg.Storage.S3 = databasetest.S3Config(os.Getenv("GRASP_TEST_S3"))

	s, err := pluginStorage.New(t.Context(), config.NewBootstrap(t.Context(), cfg).Storage, pluginStorage.Options{Schema: serverschema.New()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Close(t.Context()); err != nil {
			t.Error(err)
		}
	}()
	base, err := turnqueue.OpenPendingStore(s.DB, func() int { return 1 })
	if err != nil {
		t.Fatal(err)
	}
	queue := base.Fenced()
	switch phase {
	case "commit":
		point = commitRecoveryPoint(t, s, queue)
		data, err := json.Marshal(point)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(state, data, 0600); err != nil {
			t.Fatal(err)
		}
	case "promoted", "restored":
		validateObjects(t, s, point)
		validateRecovery(t, s, queue, point.Attachment)
	default:
		t.Fatal("unknown stage")
	}
}

func commitRecoveryPoint(t *testing.T, s *pluginStorage.Service, queue *turnqueue.PendingStore) recoveryPoint {
	t.Helper()
	ctx := t.Context()
	ref, err := s.Blobs.Put(ctx, strings.NewReader("attachment"), blob.Meta{Name: "document.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Backups.Put(ctx, drillArchive, strings.NewReader("workspace snapshot")); err != nil {
		t.Fatal(err)
	}
	head := turnqueue.PendingTurn{ID: "turn", RequestID: "request", Digest: "digest", Started: true, Payload: []byte(`{"ID":"turn","Claim":"original","Document":"` + ref.String() + `"}`)}
	if err := queue.Save(drillSession, []turnqueue.PendingTurn{head}); err != nil {
		t.Fatal(err)
	}
	stream := turnqueue.NewStream(8)
	stream.Bind(queue, drillSession)
	stream.Session(turnqueue.EventTurnBegin, nil, turnqueue.KeepBegin)
	stream.Acp([]byte(`{"text":"committed"}`))
	if stream.LastSeq() != 1 {
		t.Fatal("missing committed frame")
	}
	return recoveryPoint{Tenant: database.TenantID(s.DB), Attachment: ref}
}

func validateObjects(t *testing.T, s *pluginStorage.Service, point recoveryPoint) {
	t.Helper()
	read := func(r io.ReadCloser, want string) {
		t.Helper()
		body, err := io.ReadAll(r)
		if closeErr := r.Close(); err != nil || closeErr != nil || string(body) != want {
			t.Fatal("object not restored")
		}
	}
	r, meta, err := s.Blobs.Open(t.Context(), point.Attachment)
	if err != nil || meta.Name != "document.txt" {
		t.Fatal("missing attachment metadata")
	}
	read(r, "attachment")
	archive, err := s.Backups.Open(t.Context(), drillArchive)
	if err != nil {
		t.Fatal(err)
	}
	read(archive, "workspace snapshot")
}

func validateRecovery(t *testing.T, s *pluginStorage.Service, q *turnqueue.PendingStore, ref blob.Ref) {
	t.Helper()
	ctx := t.Context()
	old, err := q.ReadQueue(ctx, drillSession, true)
	if err != nil || len(old) != 1 || !old[0].Started || !strings.Contains(string(old[0].Payload), ref.String()) {
		t.Fatalf("missing head %v", err)
	}
	if id, err := q.Receipt(ctx, drillSession, "request", "digest"); err != nil || id != "turn" {
		t.Fatalf("lost receipt %v", err)
	}
	stream := turnqueue.NewStream(8)
	stream.Bind(q, drillSession)
	if err := stream.CatchUp(ctx); err != nil {
		t.Fatal(err)
	}
	frames, cancel := stream.Subscribe(func() (map[string]any, bool) { return nil, true }, 0)
	defer cancel()
	if len(frames) != 2 || (<-frames).Event != turnqueue.EventQueueState {
		t.Fatal("wrong replay count")
	}
	if ev := <-frames; ev.Seq != 1 || string(ev.Data) != `{"text":"committed"}` {
		t.Fatal("lost committed frame")
	}
	q.Expect(old)
	takeover := []turnqueue.PendingTurn{{ID: "turn", Started: true, Payload: []byte(`{"ID":"turn","Claim":"successor"}`)}}
	deadline := time.Now().Add(20 * time.Second)
	for {
		err := q.Save(drillSession, takeover)
		if err == nil {
			break
		}
		if !errors.Is(err, turnqueue.ErrQueueReplaced) || time.Now().After(deadline) {
			t.Fatal("failed to take over", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if epoch, err := q.ActiveEpoch(ctx, drillSession, "turn", "successor"); err != nil || epoch != 2 {
		t.Fatalf("epoch %d %v", epoch, err)
	}
	if _, err := q.ActiveEpoch(ctx, drillSession, "turn", "original"); !errors.Is(err, turnqueue.ErrQueueReplaced) {
		t.Fatal("stale writer accepted")
	}
	for claim, want := range map[string]bool{"successor": true, "original": false} {
		if owns, err := turnqueue.OwnsTurn(s.DB, drillSession, "turn", claim); err != nil || owns != want {
			t.Fatalf("restored claim %q: owns=%v %v", claim, owns, err)
		}
	}
	if err := q.Save(drillSession, nil); err != nil {
		t.Fatal(err)
	}
	t.Log("receipt=1 unseen_frames=1 attachment=1 archive=1 epoch=2 stale_writer=rejected")
}
