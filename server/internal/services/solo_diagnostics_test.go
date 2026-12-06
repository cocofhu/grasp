package services

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestSoloDiagnosticFirstTurnProviderPause(t *testing.T) {
	var op atomic.Pointer[string]
	acp, port := fakeACPServerFramesOnChat(t, func(raw []byte) {
		var msg struct {
			OpID string `json:"opId"`
		}
		if json.Unmarshal(raw, &msg) == nil {
			op.Store(&msg.OpID)
		}
	}, map[string]any{
		"type": "session_update", "update": map[string]any{
			"sessionUpdate": "tool_call", "toolCallId": "tool-first", "status": "in_progress", "title": "private tool title",
		},
	})
	t.Cleanup(acp.Close)
	solo, sbx, fg, db := newSoloFixture(t, port, 3)
	var gatewayReads, guestReads atomic.Int64
	var pause atomic.Pointer[time.Time]
	fg.OnRequest = func(*http.Request) { gatewayReads.Add(1) }
	fg.OnDiagnosticEvents = func(r *http.Request, _ string) sandbox.GatewayDiagnosticPage {
		after, _ := strconv.ParseUint(r.URL.Query().Get("after"), 10, 64)
		return pauseDiagnosticPage(after, pause.Load())
	}
	var sent atomic.Bool
	t.Cleanup(sandbox.SetExecHook(func(_ context.Context, _ string, _ int, _ string, in io.Reader) ([]byte, error) {
		if in == nil {
			return nil, nil
		}
		source, err := io.ReadAll(in)
		if err != nil || !strings.Contains(string(source), "stream_offset") {
			return nil, err
		}
		guestReads.Add(1)
		if pause.Load() != nil {
			return nil, errors.New("provider unavailable")
		}
		if id := op.Load(); id != nil && sent.CompareAndSwap(false, true) {
			row, _ := json.Marshal(map[string]any{"event": "agent.prompt_begin", "sid": "sess-first", "oid": *id,
				"ts": time.Now().UTC(), "level": "info", "msg": "private runtime message"})
			content := string(row) + "\n"
			return json.Marshal(sandbox.RuntimeDiagnosticPage{Blocks: []sandbox.RuntimeDiagnosticBlock{{
				Stream: "20261202T000000-1", Content: content, To: int64(len(content)),
			}}})
		}
		return []byte(`{"blocks":[]}`), nil
	}))
	ctx, cancel := context.WithCancel(t.Context())
	stop := sbx.StartDiagnostics(ctx)
	t.Cleanup(func() { cancel(); stop() })
	view, err := solo.Create(ctx, "alice", SoloCreateInput{AgentName: "agentA", Text: "private first message"})
	if err != nil {
		t.Fatal(err)
	}
	sid := view.SandboxID
	t.Cleanup(func() { _ = solo.Cancel(view.ID, "alice") })
	waitFor(t, "first prompt written", func() bool { return op.Load() != nil })
	waitFor(t, "automatic collection request", func() bool {
		sbx.scheduleDiagnostic(sid)
		var n int64
		return db.Model(&models.DiagnosticLog{}).Where("sandbox_id = ?", sid).Count(&n).Error == nil && n > 0
	})
	waitFor(t, "collection completed", func() bool {
		_, active := sbx.diagnostics.scheduled.Load(sid)
		return !active
	})
	var before models.DiagnosticSandbox
	if err := db.Take(&before, "sandbox_id = ?", sid).Error; err != nil || before.LastRuntimeAt == nil {
		t.Fatalf("missing durable sample: %v %+v", err, before)
	}
	row, err := sbx.Get(sid)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Microsecond)
	pause.Store(&at)
	fg.SetStatus(row.Name, "stopped")
	sbx.ReleaseVanishedSoloSandboxes(ctx)
	waitFor(t, "persist observed pause", func() bool {
		var instance models.DiagnosticSandbox
		return db.Take(&instance, "sandbox_id = ?", sid).Error == nil && instance.UnavailableAt != nil
	})
	cancel()
	stop()
	gw, guest := gatewayReads.Load(), guestReads.Load()
	preview, err := solo.PreviewDiagnostics(t.Context(), view.ID, "alice")
	if err != nil || preview.Mode != "archived" || !preview.Gaps {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	d, err := solo.ExportDiagnostics(t.Context(), view.ID, "alice", false)
	if err != nil {
		t.Fatal(err)
	}
	files := readSoloDiagnosticZIP(t, d)
	d.Close()
	if gatewayReads.Load() != gw || guestReads.Load() != guest {
		t.Fatal("preview or export contacted the provider")
	}
	if _, err := os.Stat(d.File.Name()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary zip retained: %v", err)
	}
	var runtime string
	for path, content := range files {
		if strings.Contains(content, `"ownerKind"`) || strings.Contains(content, `"ownerId"`) {
			t.Errorf("internal owner fields in %s", path)
		}
		if strings.Contains(path, "/runtime/") {
			runtime += content
		}
		if strings.Contains(content, "private ") {
			t.Errorf("default package retained free text in %s", path)
		}
	}
	for _, evidence := range []string{"agent.prompt_begin", "sess-first", *op.Load()} {
		if !strings.Contains(runtime, evidence) {
			t.Errorf("runtime missing %q: %s", evidence, runtime)
		}
	}
	for _, evidence := range []string{"agent.prompt_written", "tool.start", "status.observed_change"} {
		if !strings.Contains(files["timeline.jsonl"], evidence) {
			t.Errorf("timeline missing %q: %s", evidence, files["timeline.jsonl"])
		}
	}
	var manifest struct{ Instances []diagnosticInstanceCoverage }
	if err := json.Unmarshal([]byte(files["manifest.json"]), &manifest); err != nil || len(manifest.Instances) != 1 {
		t.Fatalf("manifest: %v %s", err, files["manifest.json"])
	}
	instance := manifest.Instances[0]
	if instance.SessionID != view.ID {
		t.Fatalf("manifest sessionId = %q, want %q", instance.SessionID, view.ID)
	}
	for _, path := range []string{"sandbox/instances.json", "platform/solo-trace.jsonl", "platform/gateway-events.jsonl"} {
		if !strings.Contains(files[path], `"sessionId":"`+view.ID+`"`) {
			t.Errorf("%s lost the Solo sessionId", path)
		}
	}
	if len(instance.Gaps) != 1 || !instance.Gaps[0].From.Equal(*before.LastRuntimeAt) || !instance.Gaps[0].To.Equal(at) || instance.Gaps[0].Reason != "unavailable_before_archive" {
		t.Fatalf("wrong pause gap = %+v", instance.Gaps)
	}
	if instance.Sources[1].Status != "partial" || instance.Sources[2].Status != "missing" {
		t.Fatalf("wrong source coverage = %+v", instance.Sources)
	}
}

func pauseDiagnosticPage(after uint64, pause *time.Time) sandbox.GatewayDiagnosticPage {
	if pause != nil && after < 9 {
		return sandbox.GatewayDiagnosticPage{Next: 9, Events: []sandbox.GatewayDiagnosticEvent{{
			ID: 9, At: *pause, Kind: "status.observed_change", From: "running", To: "stopped",
		}}}
	}
	return sandbox.GatewayDiagnosticPage{Next: after}
}

func readSoloDiagnosticZIP(t *testing.T, d *DiagnosticsDownload) map[string]string {
	t.Helper()
	stat, err := d.File.Stat()
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(d.File, stat.Size())
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]string)
	root := strings.TrimSuffix(d.Filename, ".zip") + "/"
	for _, item := range z.File {
		f, err := item.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil || !strings.HasPrefix(item.Name, root) {
			t.Fatalf("invalid entry %s: %v", item.Name, err)
		}
		out[strings.TrimPrefix(item.Name, root)] = string(data)
	}
	return out
}

func TestSoloDiagnosticOwnershipOptInAndStablePagination(t *testing.T) {
	db := newTestDB(t)
	sbx := &SandboxService{db: db, diagnostics: newSandboxDiagnostics()}
	solo := NewSoloService(db, nil, nil, nil)
	solo.sbx = sbx
	row := models.SoloSession{ID: uuid.NewString(), UserID: "alice", Status: models.SoloStatusClosed}
	now := time.Now().Add(-time.Minute).UTC()
	instance := models.DiagnosticSandbox{SandboxID: 42, OwnerKind: models.DiagnosticOwnerSolo, OwnerID: row.ID, RunID: "solo-owned-run", GatewayID: "owned-gateway", OpenedAt: now}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&instance).Error; err != nil {
		t.Fatal(err)
	}
	sbx.diagnosticCredentials(42, sandbox.Spec{Env: map[string]string{"MODEL_API_KEY": "opaque-rotated-old"}}, "", true)
	sbx.diagnosticCredentials(42, sandbox.Spec{Env: map[string]string{"MODEL_API_KEY": "opaque-rotated-new"}}, "", false)
	sbx.diagnostics.runs.Store(instance.RunID, diagnosticRunBinding{kind: models.DiagnosticOwnerSolo, ownerID: row.ID, sandbox: instance.SandboxID})
	ctx, cancel := context.WithCancel(t.Context())
	stop := sbx.StartDiagnostics(ctx)
	t.Cleanup(func() { cancel(); stop() })
	sbx.captureServerDiagnostic(ctx, []byte(fmt.Sprintf(`{"ts":%q,"level":"error","sandbox_id":42,"msg":"private server log opaque-rotated-old"}`, now.Format(time.RFC3339Nano))))
	observe := sbx.ObserveDiagnosticMCP(instance.RunID, "write_artifact")
	observe(map[string]any{"title": "private arguments opaque-rotated-new"}, "private MCP result opaque-rotated-old", false)
	waitFor(t, "scoped server and MCP events", func() bool {
		var n int64
		return db.Model(&models.DiagnosticEvent{}).Where(diagnosticOwnerWhere, models.DiagnosticOwnerSolo, row.ID).Count(&n).Error == nil && n == 3
	})
	cancel()
	stop()
	var detail models.SoloDiagnosticTurn
	solo.diagnosticTurnContent(&detail, 42, "visible prompt opaque-rotated-old", "visible answer opaque-rotated-new", nil)
	for i := range 19 {
		message := models.SoloMessage{ID: fmt.Sprintf("msg-%02d", i), SessionID: row.ID, CreatedAt: now, Role: "assistant",
			Content: "unverified original", Diagnostic: &detail}
		if err := db.Create(&message).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, turn := range []struct {
		Session string
		At      time.Time
	}{{"different-session", now}, {row.ID, now.Add(time.Hour)}} {
		message := models.SoloMessage{SessionID: turn.Session, CreatedAt: turn.At, Role: "assistant", Diagnostic: &detail, ID: "excluded-" + turn.Session}
		if err := db.Create(&message).Error; err != nil {
			t.Fatal(err)
		}
	}
	history, err := solo.Messages(row.ID, "alice")
	if err != nil || len(history) != 20 {
		t.Fatalf("message list: %d, %v", len(history), err)
	}
	for _, message := range history {
		if message.Diagnostic != nil {
			t.Fatal("ordinary history loaded diagnostic payloads")
		}
	}
	legacyRun := models.SoloArtifactRunPrefix + sanitizeID(row.ID) + "-abcdef12"
	for i, run := range []string{legacyRun, legacyRun + "-forged"} {
		if err := db.Create(&models.SandboxLog{Name: fmt.Sprintf("legacy-%d", i), RunID: run, UpdatedAt: now,
			Content: `{"level":"error","msg":"a prior credential opaque-rotated-old"}`}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := solo.ExportDiagnostics(t.Context(), row.ID, "bob", true); err == nil {
		t.Fatal("another user exported a private session")
	}
	for _, content := range []bool{false, true} {
		d, err := solo.ExportDiagnostics(t.Context(), row.ID, "alice", content)
		if err != nil {
			t.Fatal(err)
		}
		files := readSoloDiagnosticZIP(t, d)
		if _, err := solo.ExportDiagnostics(t.Context(), row.ID, "alice", false); err == nil {
			t.Error("concurrent export allowed for one session")
		}
		d.Close()
		d.Close()
		messages := files["session/messages.jsonl"]
		if !strings.Contains(files["manifest.json"], legacyRun) || strings.Contains(files["manifest.json"], "-forged") {
			t.Fatalf("incorrect historical attribution: %s", files["manifest.json"])
		}
		for path, data := range files {
			if strings.Contains(data, "opaque-rotated") || strings.Contains(data, "-forged") || (strings.Contains(data, "private ") && !content) {
				t.Errorf("unexpected content in %s: %s", path, data)
			}
		}
		if strings.Contains(files["platform/server-log.jsonl"], "private server log") != content ||
			strings.Contains(files["platform/mcp-activity.jsonl"], "private MCP result") != content {
			t.Error("incorrect Server or MCP opt-in projection")
		}
		if strings.Count(messages, "\n") != 19 || strings.Contains(messages, "excluded-") {
			t.Errorf("pagination or cutoff failed: %s", messages)
		}
		if strings.Contains(messages, "opaque-rotated") || strings.Contains(messages, "unverified original") || strings.Contains(messages, "visible prompt") != content || strings.Contains(messages, "visible answer") != content {
			t.Errorf("unsafe or missing opt-in data: %s", messages)
		}
	}
}

func TestSoloDiagnosticConcurrentGatewayReplay(t *testing.T) {
	db := newTestDB(t)
	now := time.Now().UTC()
	row := models.SoloSession{ID: "cursor-owner", UserID: "alice"}
	instance := models.DiagnosticSandbox{SandboxID: 1, OwnerKind: models.DiagnosticOwnerSolo, OwnerID: row.ID, GatewayID: "stable-gateway"}
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		return tx.Create(&instance).Error
	}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, cursor := range []uint64{20, 20, 5, 9, 5} {
		wg.Go(func() {
			err := recordGatewayDiagnostics(t.Context(), db, instance, sandbox.GatewayDiagnosticPage{Events: []sandbox.GatewayDiagnosticEvent{
				{ID: 2, At: now, Kind: "create.accepted"}, {ID: 5, At: now, Kind: "provision.ready"},
				{ID: cursor, At: now, Kind: "status.observed_change"},
			}})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var got models.DiagnosticSandbox
	if err := db.Take(&got, "sandbox_id = ?", instance.SandboxID).Error; err != nil || got.GatewayCursor != 20 || got.GatewayPruned != 0 {
		t.Fatalf("invalid checkpoint: %v %+v", err, got)
	}
	var bad int64
	if err := db.Raw("SELECT count(*) FROM (SELECT gateway_id FROM diagnostic_events GROUP BY gateway_id HAVING count(*) > 1) AS duplicated").Scan(&bad).Error; err != nil || bad != 0 {
		t.Fatalf("duplicate gateway event: %d, %v", bad, err)
	}
}

func TestSoloDiagnosticSettlingContentAndShortCredential(t *testing.T) {
	db := newTestDB(t)
	sbx := &SandboxService{db: db, diagnostics: newSandboxDiagnostics()}
	solo := NewSoloService(db, nil, nil, nil)
	solo.sbx = sbx
	row := models.SoloSession{ID: uuid.NewString(), UserID: "alice", AgentLanguage: "en"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	sbx.diagnosticCredentials(42, sandbox.Spec{Env: map[string]string{"MODEL_MAX_TOKENS": "1", "MODEL_API_KEY": "bound-credential"}}, "", true)
	c := solo.acquire(row.ID)
	c.settling = &soloDiagnosticLive{Phase: "settling", TurnID: "turn", SandboxID: 42,
		Trace: models.SoloDiagnosticTurn{Input: "my input bound-credential", Reply: "my reply bound-credential"}}
	for _, tc := range []struct{ include, known bool }{{false, true}, {true, true}, {true, false}} {
		if !tc.known {
			sbx.rememberDiagnosticSecrets(42, false, "abc")
		}
		d, err := solo.ExportDiagnostics(t.Context(), row.ID, "alice", tc.include)
		if err != nil {
			t.Fatal(err)
		}
		files := readSoloDiagnosticZIP(t, d)
		d.Close()
		live := files["session/live-turn.json"]
		if strings.Contains(live, "bound-credential") || strings.Contains(live, "my input") != (tc.include && tc.known) || strings.Contains(live, "my reply") != (tc.include && tc.known) {
			t.Fatalf("incorrect settling content: %s", live)
		}
		if strings.Contains(files["manifest.json"], "unverified_content") != (tc.include && !tc.known) {
			t.Fatal("incorrect reason for omitted turn content")
		}
		if !strings.Contains(files["summary.txt"], "Saving the completed turn") {
			t.Fatalf("wrong language in summary: %s", files["summary.txt"])
		}
	}
}

func TestSoloDiagnosticLegacyAuditSurvivesUnavailableContainerHistory(t *testing.T) {
	checkLegacyDiagnosticGap(t, newTestDB(t))
}

func TestPostgresSoloDiagnosticLegacyAuditGap(t *testing.T) {
	checkLegacyDiagnosticGap(t, postgresSoloDiagnosticDB(t))
}

func postgresSoloDiagnosticDB(t *testing.T) *gorm.DB {
	t.Helper()
	cfg := config.DatabaseConfig{Driver: "postgres", DSN: databasetest.PostgresDSN(t)}
	db, err := database.OpenWithFiles(cfg, filepath.Join(t.TempDir(), "payloads"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	return db
}

func checkLegacyDiagnosticGap(t *testing.T, db *gorm.DB) {
	t.Helper()
	solo := NewSoloService(db, nil, nil, nil)
	row := models.SoloSession{ID: uuid.NewString(), UserID: "alice"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	run := models.SoloArtifactRunPrefix + sanitizeID(row.ID) + "-abcdef12"
	if err := db.Create(&models.AuditEvent{ID: "audit", OccurredAt: time.Now().UTC(), RunID: run, Action: models.AuditActionMCPCall, Outcome: "ok"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().DropTable(&models.SandboxLog{}); err != nil {
		t.Fatal(err)
	}
	d, err := solo.ExportDiagnostics(t.Context(), row.ID, "alice", false)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	files := readSoloDiagnosticZIP(t, d)
	if !strings.Contains(files["platform/mcp-audit.jsonl"], run) {
		t.Fatal("lost an independently attributable MCP audit event")
	}
	for _, src := range d.Sources {
		if src.ID == "mcp.audit" && (src.Status != "partial" || src.Reason != "read_failed") {
			t.Fatalf("missing history gap: %+v", src)
		}
	}
}

func TestSoloDiagnosticContainerLogOverlap(t *testing.T) {
	first := "{\"ts\":\"2026-12-05T10:00:00Z\",\"msg\":\"starting\"}\n"
	second := "{\"ts\":\"2026-12-05T10:00:01Z\",\"msg\":\"ready\"}\n"
	third := "{\"ts\":\"2026-12-05T10:00:02Z\",\"msg\":\"pausing\"}\n"
	for _, tc := range []struct{ previous, current, want string }{
		{first + second, second + third, third},
		{first + second, first + second, ""},
		{first, third, third},
		{"repeated\n", "repeated\n", "repeated\n"},
	} {
		if got := string(containerLogDelta([]byte(tc.previous), []byte(tc.current))); got != tc.want {
			t.Errorf("delta = %q, want %q", got, tc.want)
		}
	}
}

func TestSoloDiagnosticEventRetention(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			var db *gorm.DB
			switch driver {
			case "sqlite":
				db = newTestDB(t)
			case "postgres":
				db = postgresSoloDiagnosticDB(t)
			case "mysql":
				cfg := config.DatabaseConfig{Driver: driver, DSN: databasetest.MySQLDSN(t)}
				var err error
				db, err = database.OpenWithFiles(cfg, filepath.Join(t.TempDir(), "payloads"))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = database.Close(db) })
			}
			checkDiagnosticEventRetention(t, db)
		})
	}
}

func checkDiagnosticEventRetention(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Create(&[]models.SoloSession{{ID: "busy", UserID: "alice"}, {ID: "small", UserID: "alice"}}).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	// A workflow can have exactly the same ID as the Solo session. Its
	// oldest event must survive Solo pruning, and all its data must survive
	// deleting the Solo owner.
	runInstance := models.DiagnosticSandbox{SandboxID: 99, OwnerKind: "run", OwnerID: "busy", OpenedAt: now}
	runRetention := models.DiagnosticEventRetention{OwnerKind: "run", OwnerID: "busy", EventsSeen: 1}
	runRows := []any{
		&runInstance,
		&models.DiagnosticLog{OwnerKind: "run", OwnerID: "busy", SandboxID: 99, At: now},
		&models.DiagnosticStream{SandboxID: 99, Stream: "backend", Offset: 42},
		&models.DiagnosticEvent{OwnerKind: "run", OwnerID: "busy", At: now, Kind: "workflow.private"},
		&runRetention,
	}
	for _, row := range runRows {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	legacy := make([]models.DiagnosticEvent, diagnosticTraceLimit+1)
	for i := range legacy {
		legacy[i] = models.DiagnosticEvent{OwnerKind: models.DiagnosticOwnerSolo, OwnerID: "busy", At: now}
	}
	if err := db.Select("owner_kind", "owner_id", "at").CreateInBatches(&legacy, 250).Error; err != nil {
		t.Fatal(err)
	}
	// Restart the collector between batches. Global IDs are already above the
	// limit before the small session receives its first event.
	logsDone := make(chan struct{})
	close(logsDone)
	flush := func(ids ...string) {
		s := &SandboxService{db: db, diagnostics: newSandboxDiagnostics()}
		ctx, cancel := context.WithCancel(t.Context())
		for _, id := range ids {
			s.recordDiagnostic(ctx, models.DiagnosticEvent{OwnerKind: models.DiagnosticOwnerSolo, OwnerID: id, Kind: "turn.finished"})
		}
		cancel()
		s.writeDiagnosticEvents(ctx, logsDone)
	}
	flush("busy", "small")
	var historyReads atomic.Int32
	const callback = "test:diagnostic_event_retention"
	if err := db.Callback().Query().Before("gorm:query").Register(callback, func(q *gorm.DB) {
		if q.Statement.Table == "diagnostic_events" {
			historyReads.Add(1)
		}
	}); err != nil {
		t.Fatal(err)
	}
	flush("small")
	if err := db.Callback().Query().Remove(callback); err != nil {
		t.Fatal(err)
	}
	if historyReads.Load() != 0 {
		t.Fatal("a small session reread its event history")
	}
	instance := models.DiagnosticSandbox{SandboxID: 1, OwnerKind: models.DiagnosticOwnerSolo, OwnerID: "busy", GatewayID: "gw", OpenedAt: now}
	if err := db.Create(&instance).Error; err != nil {
		t.Fatal(err)
	}
	page := sandbox.GatewayDiagnosticPage{Events: []sandbox.GatewayDiagnosticEvent{
		{ID: 1, At: now, Kind: "create.accepted"}, {ID: 2, At: now, Kind: "provision.ready"},
	}}
	rollback := errors.New("roll back gateway page")
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := recordGatewayDiagnostics(t.Context(), tx, instance, page); err != nil {
			return err
		}
		return rollback
	}); !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	for range 2 {
		if err := recordGatewayDiagnostics(t.Context(), db, instance, page); err != nil {
			t.Fatal(err)
		}
	}
	var writers sync.WaitGroup
	for range 2 {
		writers.Go(func() { flush("busy") })
	}
	writers.Wait()
	for id, want := range map[string]int64{"busy": diagnosticTraceLimit, "small": 2} {
		var count int64
		if err := db.Model(&models.DiagnosticEvent{}).Where(diagnosticOwnerWhere, models.DiagnosticOwnerSolo, id).Count(&count).Error; err != nil || count != want {
			t.Fatalf("%s retained %d events, want %d: %v", id, count, want, err)
		}
	}
	var oldest models.DiagnosticEvent
	if err := db.Where(diagnosticOwnerWhere, models.DiagnosticOwnerSolo, "busy").First(&oldest).Error; err != nil || oldest.ID != legacy[6].ID {
		t.Fatalf("oldest event = %d, want %d: %v", oldest.ID, legacy[6].ID, err)
	}
	var state models.DiagnosticEventRetention
	if err := db.Take(&state, diagnosticOwnerWhere, models.DiagnosticOwnerSolo, "busy").Error; err != nil || state.EventsSeen != diagnosticTraceLimit+6 {
		t.Fatalf("committed events = %d, want %d: %v", state.EventsSeen, diagnosticTraceLimit+6, err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return deleteDiagnostics(tx, models.DiagnosticOwnerSolo, "busy") }); err != nil {
		t.Fatal(err)
	}
	for _, row := range runRows {
		if err := db.First(row).Error; err != nil {
			t.Fatalf("lost another owner's %T: %v", row, err)
		}
	}
	if runRetention.EventsSeen != 1 {
		t.Fatalf("another owner's retention counter changed to %d", runRetention.EventsSeen)
	}
}

func TestPostgresSoloDiagnosticEventsDuringStatusUpdate(t *testing.T) {
	db := postgresSoloDiagnosticDB(t)
	row := models.SoloSession{ID: uuid.NewString(), UserID: "alice"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	s := &SandboxService{db: db, diagnostics: newSandboxDiagnostics()}
	ctx, cancel := context.WithCancel(t.Context())
	stop := s.StartDiagnostics(ctx)
	t.Cleanup(func() { cancel(); stop() })
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&row).Update("status", models.SoloStatusClosed).Error; err != nil {
			return err
		}
		// The status transaction keeps its row lock until the diagnostic event
		// commits on another connection.
		s.recordDiagnostic(ctx, models.DiagnosticEvent{OwnerKind: models.DiagnosticOwnerSolo, OwnerID: row.ID, Kind: "turn.finished"})
		waitFor(t, "event written during status update", func() bool {
			var count int64
			return db.Model(&models.DiagnosticEvent{}).Where(diagnosticOwnerWhere, models.DiagnosticOwnerSolo, row.ID).Count(&count).Error == nil && count == 1
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := deleteDiagnostics(tx, models.DiagnosticOwnerSolo, row.ID); err != nil {
			return err
		}
		s.recordDiagnostic(ctx, models.DiagnosticEvent{OwnerKind: models.DiagnosticOwnerSolo, OwnerID: row.ID, Kind: "late"})
		return tx.Delete(&row).Error
	}); err != nil {
		t.Fatal(err)
	}
	cancel()
	stop()
	var count int64
	if err := db.Model(&models.DiagnosticEvent{}).Where(diagnosticOwnerWhere, models.DiagnosticOwnerSolo, row.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("collector left orphan events: count=%d err=%v", count, err)
	}
	if err := db.Model(&models.DiagnosticEventRetention{}).Where(diagnosticOwnerWhere, models.DiagnosticOwnerSolo, row.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("collector left orphan retention state: count=%d err=%v", count, err)
	}
}
