package services

import (
	"context"
	"errors"

	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/diagnostics"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/cocofhu/grasp/internal/sandbox"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

// BindRunDiagnostics receives only credentials selected for this sandbox. The
// gateway callback runs before ACP readiness, including on failed startups.
func (s *SandboxService) BindRunDiagnostics(ctx context.Context, run, name, gateway string, spec sandbox.Spec, token string, fresh bool) {
	if s.diagnostics == nil || run == "" || gateway == "" {
		return
	}
	var row models.Sandbox
	db := s.db.WithContext(ctx)
	binding := db.Model(&models.DiagnosticSandbox{}).Select("sandbox_id").
		Where(diagnosticOwnerWhere, models.DiagnosticOwnerRun, run).Where("gateway_id = ?", gateway)
	lookup := db.Where("run_id = ? AND purpose = ?", run, "run")
	if err := lookup.Where("name = ? OR id IN (?)", name, binding).Take(&row).Error; err != nil {
		return
	}
	if err := s.diagnosticInstance(ctx, &row, gateway); err != nil {
		return
	}
	s.diagnostics.mu.Lock()
	s.diagnostics.runOwners[row.ID] = run
	s.diagnostics.mu.Unlock()
	variables, verified, err := runDiagnosticVariables(s.db.WithContext(ctx), run)
	if err != nil || !verified {
		s.restrictRunContent(row.ID)
		return
	}
	values := append(variables, spec.DiagnosticSecrets...)
	if spec.Env["AGENT_PROVIDER"] == string(runtime.BackendCodex) && spec.Env[runtime.EnvModelConnection] == "" {
		body, err := os.ReadFile(filepath.Join(spec.ConfigHome, runtime.CodexAuthFileName))
		tokens := diagnosticCodexSecrets(body)
		if err != nil || len(tokens) == 0 {
			s.restrictRunContent(row.ID)
			return
		}
		values = append(values, tokens...)
	}
	s.diagnosticCredentials(row.ID, spec, token, fresh, values...)
}

func (s *SandboxService) restrictRunContent(id uint) {
	s.diagnostics.mu.Lock()
	defer s.diagnostics.mu.Unlock()
	s.diagnostics.secrets[id] = nil
}

func runDiagnosticVariables(tx *gorm.DB, run string) ([]string, bool, error) {
	var vars []models.RunVariable
	if err := tx.Select("value").Where("run_id = ? AND secret = ?", run, true).Limit(diagnosticSecretCount + 1).Find(&vars).Error; err != nil {
		return nil, false, err
	}
	if len(vars) > diagnosticSecretCount {
		return nil, false, nil
	}
	var values []string
	for _, v := range vars {
		if v.Value == nil {
			continue
		}
		value, ok := v.Value.(string)
		if !ok || (value != "" && len(value) < diagnostics.MinKnownValueBytes) {
			return nil, false, nil
		}
		if value != "" {
			values = append(values, value)
		}
	}
	return values, true, nil
}

func (s *SandboxService) RunDiagnosticLoginTarget(run string, guest *sandbox.Sandbox) runtime.CodexFileIO {
	var row models.Sandbox
	if s.db.Select("id").Where("run_id = ? AND name = ? AND purpose = ?", run, guest.Name, "run").Take(&row).Error == nil {
		return codexDiagnosticTarget{Sandbox: guest, service: s, id: row.ID}
	}
	return guest
}

func (s *SandboxService) registerDiagnosticVisit(info runtime.RunSandboxInfo) {
	if info.RunID == "" || s.diagnostics == nil {
		return
	}
	var row models.Sandbox
	if s.db.Where("name = ? AND run_id = ?", info.Name, info.RunID).Take(&row).Error != nil {
		return
	}
	if err := s.diagnosticInstance(context.Background(), &row, info.Name); err != nil {
		return
	}
	var visit models.StateRun
	visits := s.db.Select("id", "iteration").Where("run_id = ? AND node_id = ?", info.RunID, info.NodeID)
	if info.Iteration > 0 {
		visits = visits.Where("iteration = ?", info.Iteration)
	} else {
		visits = visits.Where("status IN ?", []string{"running", "waiting_human"})
	}
	if err := visits.Order("id DESC").Take(&visit).Error; err == nil {
		if err := s.db.Model(&visit).UpdateColumn("diagnostic_sandbox_id", row.ID).Error; err != nil {
			log.Warn().Msg("record run visit sandbox failed")
		}
	}
	err := s.db.Model(&models.DiagnosticSandbox{}).Where("sandbox_id = ? AND (node_id = '' OR (node_id = ? AND iteration = 0))", row.ID, info.NodeID).
		Updates(map[string]any{"node_id": info.NodeID, "iteration": visit.Iteration}).Error
	if err != nil {
		log.Warn().Msg("record initial sandbox visit failed")
	}
}

// Archive at lifecycle boundaries only. Repeated teardown paths share the
// stream cursors and never provision, resume, or SSH from an export.
func (s *SandboxService) archiveRunRuntime(ctx context.Context, row *models.Sandbox) string {
	if s.diagnostics == nil || s.mgr == nil || row.RunID == "" {
		return ""
	}
	var instance models.DiagnosticSandbox
	if s.db.Where(diagnosticOwnerWhere, models.DiagnosticOwnerRun, row.RunID).Take(&instance, "sandbox_id = ?", row.ID).Error != nil || instance.GatewayID == "" {
		return ""
	}
	work, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	if previous, loaded := s.diagnostics.runArchives.LoadOrStore(row.ID, done); loaded {
		select {
		case <-previous.(chan struct{}):
		case <-work.Done():
		}
		return instance.GatewayID
	}
	defer func() { close(done); s.diagnostics.runArchives.Delete(row.ID) }()
	if instance.LastRuntimeAt != nil && time.Since(*instance.LastRuntimeAt) < 2*time.Second {
		return instance.GatewayID
	}
	guest, err := s.mgr.AttachNoEnsure(work, instance.GatewayID)
	if err != nil {
		status := "failed"
		if errors.Is(work.Err(), context.DeadlineExceeded) {
			status = "timeout"
		}
		s.updateDiagnosticState(row.ID, "runtime_state", status)
		return instance.GatewayID
	}
	s.collectDiagnosticRuntime(work, row.ID, guest)
	return instance.GatewayID
}

// Keep verifiable content usable for post-mortems after normal teardown.
// Ended bindings live only in this process and share one bounded retention
// window. Eviction or restart makes subsequent exports withhold raw text.
type retiredRunScope struct {
	id    uint
	at    time.Time
	bytes int
}

// Caller holds d.mu.
func (d *sandboxDiagnostics) retireRunScope(id uint, now time.Time) {
	if values := d.secrets[id]; values != nil {
		if slices.ContainsFunc(d.retired, func(item retiredRunScope) bool { return item.id == id }) {
			return
		}
		item := retiredRunScope{id: id, at: now}
		for _, v := range values {
			item.bytes += len(v)
		}
		d.retired = append(d.retired, item)
		d.retiredBytes += item.bytes
	} else {
		delete(d.secrets, id)
		delete(d.runOwners, id)
	}
	d.trimRunScopes(now)
}

// Caller holds d.mu. The same window as the gateway journal bounds post-mortems.
func (d *sandboxDiagnostics) trimRunScopes(now time.Time) {
	for len(d.retired) > 0 {
		first := d.retired[0]
		if len(d.retired) <= diagnosticSecretCount && d.retiredBytes <= diagnosticRuntimeSize && now.Sub(first.at) < 14*24*time.Hour {
			return
		}
		delete(d.secrets, first.id)
		delete(d.runOwners, first.id)
		d.retiredBytes -= first.bytes
		d.retired = d.retired[1:]
	}
}

func (s *SandboxService) ForgetRunDiagnostics(run string) {
	if s == nil || s.diagnostics == nil {
		return
	}
	d := s.diagnostics
	d.mu.Lock()
	defer d.mu.Unlock()
	d.retired = slices.DeleteFunc(d.retired, func(item retiredRunScope) bool {
		if d.runOwners[item.id] != run {
			return false
		}
		d.retiredBytes -= item.bytes
		return true
	})
	for id, owner := range d.runOwners {
		if owner == run {
			delete(d.runOwners, id)
			delete(d.secrets, id)
		}
	}
}

// Run content may span several sandboxes, including shared guests and retries.
// All contributing bindings must be known before any free text can leave.
type RunDiagnosticContent struct {
	Mask     diagnostics.Redactor
	Verified bool
}

func (s *SandboxService) runContentScope(tx *gorm.DB, run string, instances []models.DiagnosticSandbox) (RunDiagnosticContent, error) {
	var scope RunDiagnosticContent
	variables, verified, err := runDiagnosticVariables(tx, run)
	if err != nil {
		return scope, err
	}
	complete := s.diagnostics != nil && len(instances) > 0 && len(instances) <= 1000 && verified
	values := variables
	size := 0
	seen := make(map[string]bool)
	if s.diagnostics != nil {
		s.diagnostics.mu.Lock()
		s.diagnostics.trimRunScopes(time.Now())
		for _, i := range instances {
			bound := s.diagnostics.secrets[i.SandboxID]
			if bound == nil {
				complete = false
			}
			for _, value := range bound {
				if seen[value] {
					continue
				}
				if len(seen) >= diagnosticSecretCount || size+len(value) > diagnosticSecretBytes {
					complete = false
					break
				}
				seen[value] = true
				size += len(value)
				values = append(values, value)
			}
		}
		s.diagnostics.mu.Unlock()
	}
	scope.Mask = diagnostics.NewRedactor(values)
	if !complete {
		return scope, nil
	}
	var missing int64
	if err := tx.Model(&models.StateRun{}).Where("run_id = ? AND sandbox_ready_at IS NOT NULL AND COALESCE(diagnostic_sandbox_id, 0) = 0", run).Count(&missing).Error; err != nil || missing > 0 {
		return scope, err
	}
	boundNames := tx.Model(&models.DiagnosticSandbox{}).Select("gateway_id").Where(diagnosticOwnerWhere, models.DiagnosticOwnerRun, run)
	if err := tx.Model(&models.SandboxLog{}).Where("run_id = ? AND name NOT IN (?)", run, boundNames).Count(&missing).Error; err != nil || missing > 0 {
		return scope, err
	}
	if err := tx.Model(&models.Sandbox{}).Where("run_id = ? AND purpose = ? AND id NOT IN (?)", run, "run", tx.Model(&models.DiagnosticSandbox{}).Select("sandbox_id").Where(diagnosticOwnerWhere, models.DiagnosticOwnerRun, run)).Count(&missing).Error; err != nil || missing > 0 {
		return scope, err
	}
	scope.Verified = true
	return scope, nil
}

// RunLogSnapshot applies the same credential boundary to the existing text download.
func (s *SandboxService) RunLogSnapshot(ctx context.Context, id string) (run models.Run, states []models.StateRun, logs []models.SandboxLog, scope RunDiagnosticContent, err error) {
	err = database.ReadSnapshot(ctx, s.db, func(tx *gorm.DB) error {
		if e := tx.Select("id", "workflow_name", "workflow_version", "status", "trigger", "started_at", "branch", "duration_sec", "trace").Take(&run, "id = ?", id).Error; e != nil {
			return e
		}
		if e := tx.Where("run_id = ?", id).Order("iteration, id").Find(&states).Error; e != nil {
			return e
		}
		if e := tx.Where("run_id = ?", id).Order("node_id, updated_at, id").Find(&logs).Error; e != nil {
			return e
		}
		instances, e := readRunDiagnosticInstances(tx, id, time.Now().UTC())
		if e != nil {
			return e
		}
		scope, e = s.runContentScope(tx, id, instances)
		return e
	})
	if err != nil {
		return
	}
	run.WorkflowName, run.Branch = scope.Text(run.WorkflowName), scope.Text(run.Branch)
	run.Trigger = scope.ID(run.Trigger)
	for i := range run.Trace {
		e := &run.Trace[i]
		e.NodeID, e.To, e.Event, e.Detail = scope.ID(e.NodeID), scope.ID(e.To), runEventKind(e.Event), scope.Text(e.Detail)
		e.At = diagnosticTimestamp(e.At)
	}
	for i := range states {
		v := &states[i]
		v.NodeID, v.NodeType, v.Status = scope.ID(v.NodeID), scope.ID(v.NodeType), runDiagnosticStatus(v.Status)
		v.Error, v.OutputMd = scope.Text(v.Error), scope.Text(v.OutputMd)
		for _, key := range []string{models.OutputHandoff, models.OutputHandoffSource} {
			if raw, ok := v.Outputs[key].(string); ok {
				v.Outputs[key] = scope.Text(raw)
			}
		}
		for j := range v.Events {
			e := &v.Events[j]
			e.Text, e.Title, e.Kind, e.Status = scope.Text(e.Text), scope.Text(e.Title), runEventKind(e.Kind), runDiagnosticStatus(e.Status)
			if e.Artifact != nil {
				e.Artifact.Name, e.Artifact.Kind = scope.Text(e.Artifact.Name), scope.ID(e.Artifact.Kind)
			}
		}
		for j := range v.McpCalls {
			m := &v.McpCalls[j]
			m.At, m.Tool, m.Args, m.Result = diagnosticTimestamp(m.At), mcp.DiagnosticToolName(m.Tool), scope.Text(m.Args), scope.Text(m.Result)
		}
	}
	for i := range logs {
		l := &logs[i]
		l.Content, l.Name, l.NodeID = scope.Text(l.Content), scope.ID(l.Name), scope.ID(l.NodeID)
	}
	return
}
func diagnosticTimestamp(raw string) string {
	if _, e := time.Parse(time.RFC3339Nano, raw); e != nil {
		return ""
	}
	return raw
}
