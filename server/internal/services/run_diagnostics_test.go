package services

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/diagnostics"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/cocofhu/grasp/internal/sandbox"
)

func TestRunDiagnosticsArchiveAndLiveSnapshot(t *testing.T) {
	ctx := t.Context()
	_, s, gateway, db := newSoloFixture(t, 9100, 3)
	at := time.Now().UTC().Add(-time.Minute)
	stamp := at.Format(time.RFC3339Nano)
	const id = "run-diagnostics"
	const secret = "unlabelled-bound-value"
	const other = "unrelated-run-content"
	create := func(row any) {
		t.Helper()
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	run := models.Run{ID: id, Status: "running", StartedAt: at, Trace: []models.TraceEntry{
		{At: stamp, Event: "enter", NodeID: "review", Iteration: 2, Detail: "private trace " + secret},
		{At: time.Now().Add(time.Hour).Format(time.RFC3339Nano), Event: "exit", Detail: "future-content"},
	}}
	create(&run)
	visit := models.StateRun{RunID: id, NodeID: "review", NodeType: "agent", Iteration: 2, Status: "running", StartedAt: &at,
		Events:   []models.AcpEvent{{Kind: "message", Text: "private event " + secret}},
		McpCalls: []models.McpCall{{At: stamp, Tool: "list_files", Args: `{"password":"nested-secret","path":"private-arg"}`, Result: "private result " + secret}}}
	create(&visit)
	create(&models.AuditEvent{ID: "call", RunID: id, NodeID: "review", Action: models.AuditActionMCPCall, ResourceID: "list_files", OccurredAt: at, Outcome: "ok", Payload: map[string]any{"raw": "private audit"}})
	create(&models.AuditEvent{ID: "elsewhere", RunID: "run-elsewhere", NodeID: other, Action: models.AuditActionMCPCall, OccurredAt: at})
	row := models.Sandbox{Name: "gateway-run-diag", RunID: id, NodeID: "review", Purpose: "run", Status: "running"}
	create(&row)
	gateway.Seed(row.Name)
	gateway.SetLogs(row.Name, "private container "+secret+"\n")
	s.RegisterRunSandbox(runtime.RunSandboxInfo{Name: row.Name, RunID: id, NodeID: "review"})
	s.BindRunDiagnostics(ctx, id, row.Name, row.Name, sandbox.Spec{Env: map[string]string{"API_KEY": secret}}, "", true)
	var exporting atomic.Bool
	var journal, unexpected, ssh atomic.Int64
	gateway.OnRequest = func(r *http.Request) {
		if exporting.Load() && !strings.HasSuffix(r.URL.Path, "/events") {
			unexpected.Add(1)
		}
	}
	gateway.OnDiagnosticEvents = func(r *http.Request, name string) sandbox.GatewayDiagnosticPage {
		journal.Add(1)
		return sandbox.GatewayDiagnosticPage{Next: 2, Events: []sandbox.GatewayDiagnosticEvent{
			{ID: 1, At: at, Kind: "create", To: "running", RequestID: "known-request"},
			{ID: 2, At: time.Now().Add(time.Hour), Kind: "future-event"},
		}}
	}
	t.Cleanup(sandbox.SetExecHook(func(_ context.Context, _ string, _ int, _ string, input io.Reader) ([]byte, error) {
		if input == nil {
			return nil, nil
		}
		script, err := io.ReadAll(input)
		if err != nil || !strings.Contains(string(script), "stream_offset") {
			return nil, err
		}
		ssh.Add(1)
		raw := `{"ts":"` + stamp + `","event":"agent.prompt_begin","level":"info","msg":"private runtime ` + secret + `"}` + "\n"
		return json.Marshal(sandbox.RuntimeDiagnosticPage{Blocks: []sandbox.RuntimeDiagnosticBlock{{Stream: "20261205T120000-1", To: int64(len(raw)), Content: raw}}})
	}))
	record, _ := json.Marshal(map[string]any{"run_id": id, "sandbox_id": row.ID, "ts": at, "level": "warn", "msg": "private server " + secret})
	s.captureServerDiagnostic(ctx, record)
	select {
	case e := <-s.diagnostics.events:
		if e.OwnerKind != models.DiagnosticOwnerRun || e.OwnerID != id {
			t.Fatal("wrong server log owner")
		}
		create(&e)
	default:
		t.Fatal("run server log was dropped")
	}
	s.archiveLog(ctx, row.Name)
	if ssh.Load() != 1 {
		t.Fatalf("archive did not capture runtime: %d", ssh.Load())
	}
	exporting.Store(true)
	prev, err := s.PreviewRunDiagnostics(ctx, id)
	if err != nil || prev.Instances != 1 || prev.Mode != "live" || journal.Load() != 0 {
		t.Fatalf("preview %+v, %v", prev, err)
	}
	export := func(include bool) map[string]string {
		t.Helper()
		d, err := s.ExportRunDiagnostics(ctx, id, include)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		files := readSoloDiagnosticZIP(t, d)
		for name, data := range files {
			for _, bad := range []string{secret, "nested-secret", other, "future-content", "future-event", "private audit"} {
				if strings.Contains(data, bad) {
					t.Fatalf("%s contains %q", name, bad)
				}
			}
		}
		return files
	}
	files := export(false)
	for name, data := range files {
		if strings.Contains(data, "private") {
			t.Fatalf("metadata includes body in %s", name)
		}
	}
	if !strings.Contains(files["manifest.json"], diagnostics.Format) || !strings.Contains(files["timeline.jsonl"], "known-request") || !strings.Contains(files["timeline.jsonl"], `"tsKind":"derived"`) || !strings.Contains(files["timeline.jsonl"], `"iteration":2`) {
		t.Fatalf("missing timeline metadata: %v", files["timeline.jsonl"])
	}
	if !strings.Contains(files["platform/mcp-audit.jsonl"], `"nodeId":"review"`) {
		t.Fatal("missing scoped MCP audit")
	}
	full := export(true)
	var body strings.Builder
	for _, v := range full {
		body.WriteString(v)
	}
	for _, want := range []string{"private event", "private trace", "private-arg", "private result", "private runtime", "private container", "private server"} {
		if !strings.Contains(body.String(), want) {
			t.Errorf("opt-in ZIP omitted %q", want)
		}
	}
	if journal.Load() != 2 || unexpected.Load() != 0 || ssh.Load() != 1 {
		t.Fatalf("live export touched provider/guest: %d, %d, %d", journal.Load(), unexpected.Load(), ssh.Load())
	}
	_, states, logs, scope, err := s.RunLogSnapshot(ctx, id)
	if err != nil || !scope.Verified || len(states) != 1 || len(logs) != 1 || strings.Contains(states[0].Events[0].Text, secret) || strings.Contains(states[0].McpCalls[0].Args, "nested-secret") || strings.Contains(logs[0].Content, secret) {
		t.Fatalf("text snapshot redaction failed: %v", err)
	}
	// Normal teardown preserves the verified scope for a post-mortem.
	s.finishDiagnosticInstance(ctx, &row)
	if err := db.Delete(&row).Error; err != nil {
		t.Fatal(err)
	}
	post := export(true)
	var found bool
	for _, data := range post {
		found = found || strings.Contains(data, "private event")
	}
	if !found {
		t.Fatal("normal sandbox teardown discarded verifiable node events")
	}
	s.ForgetRunDiagnostics(id)
	_, _, _, scope, err = s.RunLogSnapshot(ctx, id)
	if err != nil || scope.Verified {
		t.Fatal("explicit deletion retained a run credential scope")
	}
	// Another process can trust only data redacted at capture. The old raw
	// state, archived Docker text and opt-in MCP arguments are unverified.
	restarted := &SandboxService{db: db, mgr: s.mgr, diagnostics: newSandboxDiagnostics()}
	_, states, logs, scope, err = restarted.RunLogSnapshot(ctx, id)
	if err != nil || scope.Verified || states[0].Events[0].Text != "" || logs[0].Content != "" {
		t.Fatalf("unverified text snapshot: %v", err)
	}
	d, err := restarted.ExportRunDiagnostics(ctx, id, true)
	if err != nil {
		t.Fatal(err)
	}
	saved := readSoloDiagnosticZIP(t, d)
	d.Close()
	if !strings.Contains(saved["manifest.json"], "unverified_content") {
		t.Fatal("missing unverified-content gap")
	}
	for _, data := range saved {
		if strings.Contains(data, "private event") || strings.Contains(data, "private-arg") {
			t.Fatal("unverified workflow body escaped")
		}
	}
}

func TestRunDiagnosticsExpiredAndDestroyedWithoutArchive(t *testing.T) {
	_, s, fg, db := newSoloFixture(t, 9101, 2)
	end := time.Now().UTC().Add(-15 * 24 * time.Hour)
	run := models.Run{ID: "run-old", Status: "completed", StartedAt: end}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	old := models.DiagnosticSandbox{OwnerKind: models.DiagnosticOwnerRun, OwnerID: run.ID, RunID: run.ID, NodeID: "old-node", SandboxID: 12, GatewayID: "old-gateway", OpenedAt: end.Add(-time.Hour), EndedAt: &end}
	if err := db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int64
	fg.OnRequest = func(*http.Request) { requests.Add(1) }
	d, err := s.ExportRunDiagnostics(t.Context(), run.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	meta := readSoloDiagnosticZIP(t, d)["manifest.json"]
	d.Close()
	for _, want := range []string{"gateway_retention_14d", "destroyed_without_archive", "old-node"} {
		if !strings.Contains(meta, want) {
			t.Errorf("missing %s", want)
		}
	}
	if requests.Load() != 0 {
		t.Errorf("expired run contacted gateway %d times", requests.Load())
	}
	if err := NewRunService(db).Delete(run.ID); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&models.DiagnosticSandbox{}).Where(diagnosticOwnerWhere, models.DiagnosticOwnerRun, run.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("deleted run retained diagnostics: %d %v", count, err)
	}
}
