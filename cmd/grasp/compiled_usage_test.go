package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	pathpkg "path"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	"github.com/cocofhu/grasp/plugins/usage/api"
	"github.com/cocofhu/grasp/plugins/usage/api/queries"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
)

const interruptedBeforeReceipt = 42

func TestCompiledUsageReplay(t *testing.T) {
	useTestRedis(t)
	if dsn := os.Getenv("GRASP_TEST_USAGE_DB"); dsn != "" {
		interruptUsageWriter(t, dsn, os.Getenv("GRASP_TEST_USAGE_ENDPOINT"))
		return
	}

	dsn := databasetest.PostgresDSN(t)
	cfg := &config.Config{}
	cfg.Database = config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: dsn}
	cfg.Storage.S3 = databasetest.S3Server(t)
	child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestCompiledUsageReplay$")
	child.Env = append(os.Environ(), "GRASP_TEST_USAGE_DB="+dsn, "GRASP_TEST_USAGE_ENDPOINT="+cfg.Storage.S3.Endpoint)
	output, err := child.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != interruptedBeforeReceipt {
		t.Fatalf("writer did not stop before SQL: %v\n%s", err, output)
	}

	// Inspect the installation without starting any service that could replay it.
	db, err := serverschema.New().OpenExisting(cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	checkUsageLedger(t, db, 0)
	s3 := cfg.Storage.S3
	s3.Prefix = pathpkg.Join(s3.Prefix, "usage")
	if err := database.Close(db); err != nil {
		t.Fatal(err)
	}
	bucket, err := objectstore.NewS3(s3, 0)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := bucket.List(t.Context(), "reports")
	if err != nil || len(keys) != 1 {
		t.Fatalf("journal after interruption: %v, %v", keys, err)
	}
	t.Log("after interruption: 1 journal object, 0 receipts, 0 events")
	stream, err := bucket.Open(t.Context(), keys[0])
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(stream)
	if err := errors.Join(err, stream.Close()); err != nil {
		t.Fatal(err)
	}
	first := restartUsageServices(t, cfg)
	// Redeliver the identical object as if the first deletion was lost.
	if _, err := bucket.Put(t.Context(), keys[0], bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	if second := restartUsageServices(t, cfg); first != second {
		t.Fatalf("second restart replaced the event: %+v -> %+v", first, second)
	}
}

func interruptUsageWriter(t *testing.T, dsn, endpoint string) {
	t.Helper()
	cfg := &config.Config{}
	cfg.Database = config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: dsn}
	cfg.Storage.S3 = databasetest.S3Config(endpoint)
	var options serviceInputs
	options.Storage.Schema = serverschema.New()
	node, _, err := openServices(t.Context(), cfg, options)
	if err != nil {
		t.Fatal(err)
	}
	checkUsageLedger(t, node.Storage.DB, 0)
	if err := node.Storage.DB.Callback().Create().Before("gorm:create").Register("interrupt-usage", func(tx *gorm.DB) {
		if tx.Statement.Table == "token_usage_reports" {
			os.Exit(interruptedBeforeReceipt)
		}
	}); err != nil {
		t.Fatal(err)
	}
	node.Usage.Reporter.Report(t.Context(), usageinput.Report{
		ID: "turn", SessionID: "chat", Source: tokens.TokenLedgerSourceConversation,
		Usage: &tokens.TokenUsage{InputTokens: 20, OutputTokens: 7, CacheReadTokens: 3, CacheWriteTokens: 1},
	})
	t.Fatal("reporting returned without attempting to insert a receipt")
}

func restartUsageServices(t *testing.T, cfg *config.Config) api.Event {
	t.Helper()
	var options serviceInputs
	options.Storage.Schema = serverschema.New()
	node, release, err := openServices(t.Context(), cfg, options)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := release(t.Context()); err != nil {
			t.Error(err)
		}
	}()
	if keys, err := node.Storage.UsageBucket.List(t.Context(), "reports"); err != nil || len(keys) != 0 {
		t.Fatalf("journal after restart: %v, %v", keys, err)
	}
	event := checkUsageLedger(t, node.Storage.DB, 1)
	t.Logf("after restart: 0 journal objects, 1 receipt, event %d, %d tokens", event.ID, event.Total())
	return event
}

func checkUsageLedger(t *testing.T, db *gorm.DB, want int) api.Event {
	t.Helper()
	reader := queries.ReaderFor(db)
	status, err := reader.SessionUsage(t.Context(), "chat")
	if err != nil || status.Reported != int64(want) || status.Incomplete != 0 {
		t.Fatalf("want %d complete receipts, got %+v, %v", want, status, err)
	}
	events, err := reader.Events(t.Context(), api.EventFilter{}, api.EventCursor{})
	if err != nil || len(events) != want {
		t.Fatalf("want %d events, got %+v, %v", want, events, err)
	}
	if want == 0 {
		return api.Event{}
	}
	event := events[0]
	if event.ID == 0 || event.ReportID == "" || event.SessionID != "chat" ||
		event.InputTokens != 20 || event.OutputTokens != 7 || event.CacheReadTokens != 3 || event.CacheWriteTokens != 1 {
		t.Fatalf("recovered event: %+v", event)
	}
	return event
}
