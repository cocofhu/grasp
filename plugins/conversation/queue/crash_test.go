package turnqueue

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

const crashKey = "interrupted"

func committedHead() []PendingTurn {
	head := executionHead("first")
	head[0].RequestID = "request"
	head[0].Digest = "digest"
	return head
}

// Launch a real owner so the test cannot rely on an orderly defer, an in-memory
// queue, a local clock change or a cooperative release.
func TestLeaseHolderProcess(t *testing.T) {
	if os.Getenv("GRASP_TEST_HOLDER") != "1" {
		t.Skip("child of TestClusterOwnerKilled")
	}
	cfg := config.DatabaseConfig{Driver: config.DatabaseDriver(os.Getenv("GRASP_TEST_DRIVER")), DSN: os.Getenv("GRASP_TEST_DATABASE")}
	db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	a := NewPendingStore(db).Fenced()
	if err := a.Save(crashKey, committedHead()); err != nil {
		t.Fatal(err)
	}
	stream := NewStream(8)
	stream.Bind(a, crashKey)
	stream.Session(EventTurnBegin, nil, KeepBegin)
	stream.Acp([]byte(`{"text":"committed"}`))
	if stream.LastSeq() != 1 {
		t.Fatal("could not publish frame before interruption")
	}
	fmt.Println("lease-and-frame-committed")
	var wait [1]byte
	_, _ = os.Stdin.Read(wait[:])
	t.Fatal("child exited normally")
}

func killLeaseHolder(t *testing.T, cfg config.DatabaseConfig) time.Time {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLeaseHolderProcess$")
	cmd.Env = append(os.Environ(), "GRASP_TEST_HOLDER=1", "GRASP_TEST_DRIVER="+string(cfg.Driver), "GRASP_TEST_DATABASE="+cfg.DSN)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close() }()
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(output)
	for lines.Scan() {
		if lines.Text() != "lease-and-frame-committed" {
			continue
		}
		start := time.Now()
		if err := cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Wait(); err == nil || ctx.Err() != nil {
			t.Fatal("owner was not forcibly stopped")
		}
		return start
	}
	t.Fatalf("owner closed before publishing frame: %v", cmd.Wait())
	return time.Time{}
}

func TestClusterOwnerKilled(t *testing.T) {
	if os.Getenv("GRASP_CLUSTER_TEST") != "1" {
		t.Skip("run scripts/check-cluster.py to interrupt a worker process")
	}
	t.Parallel()
	for driver, dsn := range map[config.DatabaseDriver]func(*testing.T) string{
		config.DatabaseDriverPostgres: databasetest.PostgresDSN, config.DatabaseDriverMySQL: databasetest.MySQLDSN,
	} {
		t.Run(string(driver), func(t *testing.T) {
			t.Parallel()
			verifyKilledOwner(t, config.DatabaseConfig{Driver: driver, DSN: dsn(t)})
		})
	}
}

func verifyKilledOwner(t *testing.T, cfg config.DatabaseConfig) {
	t.Helper()

	if os.Getenv("GRASP_TEST_S3") == "" {
		t.Fatal("controller replacement requires a test bucket")
	}
	db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	start := killLeaseHolder(t, cfg)
	peer := NewPendingStore(db).Fenced()
	old, err := peer.ReadQueue(t.Context(), crashKey, true)
	if err != nil || len(old) != 1 || claimOf(old[0].Payload) != "first" {
		t.Fatalf("could not restore shared payload: %d %v", len(old), err)
	}
	peer.Expect(old)
	if err := peer.Save(crashKey, executionHead("second")); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("live activation replaced: %v", err)
	}
	stream := NewStream(8)
	stream.Bind(peer, crashKey)
	if err := stream.CatchUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	frames, stop := stream.Subscribe(func() (map[string]any, bool) { return nil, true }, 0)
	defer stop()
	if len(frames) != 2 || (<-frames).Event != EventQueueState {
		t.Fatalf("unexpected replay count: %d", len(frames))
	}
	if ev := <-frames; ev.Seq != 1 || string(ev.Data) != `{"text":"committed"}` {
		t.Fatalf("lost committed event: %d", ev.Seq)
	}
	awaitExpiry(t, peer, old[0].Payload, start)
	if err := peer.Save(crashKey, executionHead("second")); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	if epoch, err := peer.ActiveEpoch(t.Context(), crashKey, "turn", "second"); err != nil || epoch != 2 {
		t.Fatalf("takeover epoch = %d %v", epoch, err)
	}
	if id, err := peer.Receipt(t.Context(), crashKey, "request", "digest"); err != nil || id != "turn" {
		t.Fatalf("lost receipt: %q %v", id, err)
	}
	if err := peer.Save(crashKey, nil); err != nil {
		t.Fatal(err)
	}
	t.Logf("kill_takeover_ms=%d recovered_cursor=2", elapsed.Milliseconds())
}
