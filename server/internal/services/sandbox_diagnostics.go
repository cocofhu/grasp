package services

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/diagnostics"
	"github.com/cocofhu/grasp/internal/logging"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	diagnosticTraceLimit    = 20000
	diagnosticRuntimeSize   = 32 << 20
	diagnosticContainerSize = 256 << 10
)

const diagnosticSecretCount = 512
const diagnosticSecretBytes = 1 << 20

const diagnosticOwnerWhere = "owner_kind = ? AND owner_id = ?"

type diagnosticOwner struct {
	kind, id string
}

type sandboxDiagnostics struct {
	runOwners    map[uint]string
	retired      []retiredRunScope
	retiredBytes int
	runArchives  sync.Map // sandbox ID to in-progress lifecycle capture
	exports      diagnosticExportLimiter
	events       chan models.DiagnosticEvent
	serverLog    chan []byte
	samples      chan uint
	scheduled    sync.Map
	locks        [64]sync.Mutex
	dropMu       sync.Mutex
	dropped      map[diagnosticOwner]uint64
	mu           sync.Mutex
	secrets      map[uint][]string
	runs         sync.Map // authenticated, in-process Solo run bindings
}

func newSandboxDiagnostics() *sandboxDiagnostics {
	return &sandboxDiagnostics{
		events:    make(chan models.DiagnosticEvent, 4096),
		serverLog: make(chan []byte, 256),
		samples:   make(chan uint, 128),
		secrets:   make(map[uint][]string),
		runOwners: make(map[uint]string),
		dropped:   make(map[diagnosticOwner]uint64),
	}
}

// recordDiagnostic never performs storage IO in a turn callback.
func (s *SandboxService) recordDiagnostic(ctx context.Context, event models.DiagnosticEvent) {
	if s == nil || s.diagnostics == nil || (event.OwnerKind != models.DiagnosticOwnerSolo && event.OwnerKind != models.DiagnosticOwnerRun) || event.OwnerID == "" {
		return
	}
	if event.At.IsZero() {
		event.At = time.Now().UTC()
	}
	if event.RequestID == "" {
		event.RequestID = sandbox.DiagnosticRequestID(ctx)
	}
	if event.Source == "" {
		event.Source = "platform.trace"
	}
	select {
	case s.diagnostics.events <- event:
	default:
		s.diagnostics.droppedEvents(diagnosticOwner{event.OwnerKind, event.OwnerID}, 1)
	}
}

func (d *sandboxDiagnostics) droppedEvents(id diagnosticOwner, count uint64) {
	d.dropMu.Lock()
	defer d.dropMu.Unlock()
	if _, known := d.dropped[id]; !known && len(d.dropped) >= 4096 {
		for key := range d.dropped {
			delete(d.dropped, key)
			break
		}
	}
	d.dropped[id] += count
}

func (d *sandboxDiagnostics) ownerDrops(id diagnosticOwner) uint64 {
	d.dropMu.Lock()
	defer d.dropMu.Unlock()
	return d.dropped[id]
}

func (s *SandboxService) traceSoloSandbox(ctx context.Context, row *models.Sandbox, kind, status string) {
	if row.Purpose == SandboxPurposeSolo {
		s.recordDiagnostic(ctx, models.DiagnosticEvent{OwnerKind: models.DiagnosticOwnerSolo, OwnerID: row.ThreadID, SandboxID: row.ID, Kind: kind, Status: status})
	}
}

func (s *SandboxService) diagnosticInstance(ctx context.Context, row *models.Sandbox, gatewayID string) error {
	kind, owner := sandboxDiagnosticOwner(row)
	if owner == "" {
		return nil
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockDiagnosticOwner(tx.Clauses(clause.Locking{Strength: "UPDATE"}), kind, owner); err != nil {
			return err
		}
		instance := models.DiagnosticSandbox{
			SandboxID: row.ID, OwnerKind: kind, OwnerID: owner, GatewayID: gatewayID, RunID: row.RunID, OpenedAt: row.CreatedAt.UTC(),
		}
		if kind == models.DiagnosticOwnerRun {
			instance.NodeID = row.NodeID
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&instance).Error
	})
	if err == nil && s.diagnostics != nil && kind == models.DiagnosticOwnerSolo && row.RunID != "" {
		s.diagnostics.runs.Store(row.RunID, diagnosticRunBinding{kind: models.DiagnosticOwnerSolo, ownerID: row.ThreadID, sandbox: row.ID})
	}
	return err
}

func sandboxDiagnosticOwner(row *models.Sandbox) (string, string) {
	switch row.Purpose {
	case SandboxPurposeSolo:
		return models.DiagnosticOwnerSolo, row.ThreadID
	case "run":
		return models.DiagnosticOwnerRun, row.RunID
	}
	return "", ""
}

// lockDiagnosticOwner coordinates collection with deletion of its parent.
func lockDiagnosticOwner(tx *gorm.DB, kind, id string) error {
	if kind == models.DiagnosticOwnerRun {
		return tx.Select("id").Take(&models.Run{}, "id = ?", id).Error
	}
	if kind != models.DiagnosticOwnerSolo {
		return gorm.ErrRecordNotFound
	}
	return tx.Select("id").Take(&models.SoloSession{}, "id = ?", id).Error
}

func (s *SandboxService) diagnosticBinding(ctx context.Context, id uint, gatewayID string) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var row models.Sandbox
	if err := s.db.WithContext(ctx).Take(&row, id).Error; err != nil || row.Purpose != SandboxPurposeSolo {
		return
	}
	if err := s.diagnosticInstance(ctx, &row, gatewayID); err != nil {
		log.Warn().Msg("record sandbox diagnostic owner failed")
		return
	}
	if err := s.db.WithContext(ctx).Model(&models.DiagnosticSandbox{}).
		Where(diagnosticOwnerWhere, models.DiagnosticOwnerSolo, row.ThreadID).Where("sandbox_id = ? AND gateway_id = ''", id).Update("gateway_id", gatewayID).Error; err != nil {
		log.Warn().Msg("record sandbox diagnostic binding failed")
	}
	s.scheduleDiagnostic(id)
}

func (s *SandboxService) diagnosticCredentials(id uint, spec sandbox.Spec, token string, newGuest bool, extra ...string) {
	if s.diagnostics == nil {
		return
	}
	var values []string
	for name, value := range spec.Env {
		if diagnostics.SensitiveKey(name) {
			values = append(values, value)
		}
	}
	for _, cred := range spec.GitCredentials {
		values = append(values, cred.Secret)
	}
	values = append(values, token)
	values = append(values, extra...)
	s.rememberDiagnosticSecrets(id, newGuest, values...)
}

func (s *SandboxService) rememberDiagnosticSecrets(id uint, newGuest bool, values ...string) {
	if s.diagnostics == nil {
		return
	}
	s.diagnostics.mu.Lock()
	defer s.diagnostics.mu.Unlock()
	previous, known := s.diagnostics.secrets[id]
	if (!known && !newGuest) || (known && previous == nil) {
		return
	}
	if previous == nil {
		previous = []string{}
	}
	for _, value := range values {
		// A short bound credential cannot be safely replaced in arbitrary text.
		// Keep typed diagnostic fields and withhold free text for this guest.
		if value != "" && len(value) < diagnostics.MinKnownValueBytes {
			s.diagnostics.secrets[id] = nil
			return
		}
		if value != "" && !slices.Contains(previous, value) {
			previous = append(previous, value)
		}
	}
	total := 0
	for _, value := range previous {
		total += len(value)
	}
	if len(previous) > diagnosticSecretCount || total > diagnosticSecretBytes {
		previous = nil // withhold free text if the complete scope cannot fit
	}
	s.diagnostics.secrets[id] = previous
}

func (s *SandboxService) diagnosticRedactor(id uint) (diagnostics.Redactor, bool) {
	if s == nil || s.diagnostics == nil {
		return diagnostics.Redactor{}, false
	}
	s.diagnostics.mu.Lock()
	values, known := s.diagnostics.secrets[id]
	values = slices.Clone(values)
	s.diagnostics.mu.Unlock()
	return diagnostics.NewRedactor(values), known && values != nil
}

func (s *SandboxService) finishDiagnosticInstance(ctx context.Context, row *models.Sandbox) {
	kind, owner := sandboxDiagnosticOwner(row)
	if s.diagnostics == nil || owner == "" {
		return
	}
	if err := s.db.WithContext(ctx).Model(&models.DiagnosticSandbox{}).
		Where(diagnosticOwnerWhere, kind, owner).Where("sandbox_id = ?", row.ID).Update("ended_at", time.Now().UTC()).Error; err != nil {
		log.Warn().Msg("record sandbox diagnostic termination failed")
	}
	s.diagnostics.mu.Lock()
	if kind == models.DiagnosticOwnerRun {
		s.diagnostics.retireRunScope(row.ID, time.Now())
	} else {
		delete(s.diagnostics.secrets, row.ID)
	}
	s.diagnostics.mu.Unlock()
	if kind == models.DiagnosticOwnerSolo {
		s.diagnostics.runs.Delete(row.RunID)
		s.scheduleDiagnostic(row.ID)
	}
}

func (s *SandboxService) scheduleDiagnostic(id uint) {
	if s.diagnostics == nil || id == 0 {
		return
	}
	if _, queued := s.diagnostics.scheduled.LoadOrStore(id, true); queued {
		return
	}
	select {
	case s.diagnostics.samples <- id:
	default:
		s.diagnostics.scheduled.Delete(id)
	}
}

// StartDiagnostics shares the existing server shutdown boundary. Four workers
// handle all guest IO and the separate writer batches hot-path observations.
func (s *SandboxService) StartDiagnostics(ctx context.Context) func() {
	removeSink := logging.SetDiagnosticSink(s.offerServerDiagnostic)
	var work sync.WaitGroup
	logsDone := make(chan struct{})
	work.Go(func() {
		defer close(logsDone)
		for {
			select {
			case <-ctx.Done():
				// Finish resolving records already accepted before the writer drains.
				drain, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				for range len(s.diagnostics.serverLog) {
					if drain.Err() != nil {
						break
					}
					s.captureServerDiagnostic(drain, <-s.diagnostics.serverLog)
				}
				return
			case raw := <-s.diagnostics.serverLog:
				s.captureServerDiagnostic(ctx, raw)
			}
		}
	})
	work.Go(func() { s.writeDiagnosticEvents(ctx, logsDone) })
	work.Go(func() { s.scanDiagnostics(ctx) })
	for range 4 {
		work.Go(func() {
			for {
				select {
				case <-ctx.Done():
					return
				case id := <-s.diagnostics.samples:
					job, cancel := context.WithTimeout(ctx, 10*time.Second)
					s.sampleDiagnostic(job, id)
					cancel()
					s.diagnostics.scheduled.Delete(id)
				}
			}
		})
	}
	return func() {
		removeSink()
		work.Wait()
	}
}

func (s *SandboxService) scanDiagnostics(ctx context.Context) {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	last := make(map[uint]time.Time)
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			s.diagnostics.mu.Lock()
			s.diagnostics.trimRunScopes(now)
			s.diagnostics.mu.Unlock()
			var rows []models.Sandbox
			if err := s.db.WithContext(ctx).Where("purpose = ? AND status = ?", SandboxPurposeSolo, "running").Find(&rows).Error; err != nil {
				continue
			}
			next := make(map[uint]time.Time, len(rows))
			for i := range rows {
				row := &rows[i]
				every := 5 * time.Minute
				if s.modelBusy(row) {
					every = 30 * time.Second
				}
				next[row.ID] = last[row.ID]
				if now.Sub(last[row.ID]) >= every {
					s.scheduleDiagnostic(row.ID)
					next[row.ID] = now
				}
			}
			var ended []models.DiagnosticSandbox
			if err := s.db.WithContext(ctx).Select("sandbox_id").Where("owner_kind = ?", models.DiagnosticOwnerSolo).Where("ended_at > ? AND (last_gateway_at IS NULL OR last_gateway_at < ended_at)",
				now.Add(-30*time.Minute)).Limit(128).Find(&ended).Error; err == nil {
				for _, instance := range ended {
					next[instance.SandboxID] = last[instance.SandboxID]
					if now.Sub(last[instance.SandboxID]) >= time.Minute {
						s.scheduleDiagnostic(instance.SandboxID)
						next[instance.SandboxID] = now
					}
				}
			}
			last = next
		}
	}
}

func (s *SandboxService) writeDiagnosticEvents(ctx context.Context, logsDone <-chan struct{}) {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	pending := make([]models.DiagnosticEvent, 0, 100)
	flush := func() {
		if len(pending) == 0 {
			return
		}
		writeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		groups := make(map[diagnosticOwner][]models.DiagnosticEvent)
		for _, event := range pending {
			owner := diagnosticOwner{event.OwnerKind, event.OwnerID}
			groups[owner] = append(groups[owner], event)
		}
		for owner, events := range groups {
			err := s.db.WithContext(writeCtx).Transaction(func(tx *gorm.DB) error {
				// Deletion takes FOR UPDATE before removing diagnostics. On
				// PostgreSQL a key-share lock still permits ordinary status updates.
				strength := "SHARE"
				if tx.Name() == "postgres" {
					strength = "KEY SHARE"
				}
				if err := lockDiagnosticOwner(tx.Clauses(clause.Locking{Strength: strength}), owner.kind, owner.id); err != nil {
					return err
				}
				insert := tx.CreateInBatches(events, 100)
				if insert.Error != nil {
					return insert.Error
				}
				return pruneDiagnosticEvents(tx, owner.kind, owner.id, insert.RowsAffected)
			})
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				s.diagnostics.droppedEvents(owner, uint64(len(events)))
				log.Warn().Msg("write Solo diagnostics batch failed")
			}
		}
		pending = pending[:0]
	}
	for {
		select {
		case event := <-s.diagnostics.events:
			pending = append(pending, event)
			if len(pending) == cap(pending) {
				flush()
			}
		case <-tick.C:
			flush()
		case <-ctx.Done():
			<-logsDone
			for range len(s.diagnostics.events) {
				pending = append(pending, <-s.diagnostics.events)
			}
			flush()
			return
		}
	}
}

// Account for the rows inserted by this transaction. A full session only needs
// to find the oldest rows displaced by this batch in the (owner_kind, owner_id, id) index.
func pruneDiagnosticEvents(tx *gorm.DB, kind, id string, added int64) error {
	if added == 0 {
		return nil
	}
	state := models.DiagnosticEventRetention{OwnerKind: kind, OwnerID: id}
	seen := clause.Column{Table: clause.CurrentTable, Name: "events_seen"}
	upsert := clause.OnConflict{
		Columns:   []clause.Column{{Name: "owner_kind"}, {Name: "owner_id"}},
		DoUpdates: clause.Assignments(map[string]any{"events_seen": gorm.Expr("? + ?", seen, added)}),
	}
	if err := tx.Clauses(upsert, clause.Returning{Columns: []clause.Column{{Name: "events_seen"}}}).Create(&state).Error; err != nil {
		return err
	}
	if tx.Name() == "mysql" {
		// MySQL has no INSERT ... RETURNING. Read the row locked by the upsert.
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&state).Error; err != nil {
			return err
		}
	}
	overflow := min(added, state.EventsSeen-diagnosticTraceLimit)
	if state.EventsSeen == 0 {
		// Only the first writer creates a zero counter. Include rows saved
		// by older servers and the current batch in the same transaction.
		var retained int64
		if err := tx.Model(&models.DiagnosticEvent{}).Where(diagnosticOwnerWhere, kind, id).Count(&retained).Error; err != nil {
			return err
		}
		if err := tx.Model(&state).UpdateColumn("events_seen", retained).Error; err != nil {
			return err
		}
		overflow = retained - diagnosticTraceLimit
	}
	if overflow <= 0 {
		return nil
	}
	var boundary []uint64
	if err := tx.Model(&models.DiagnosticEvent{}).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where(diagnosticOwnerWhere, kind, id).Order("id ASC").Offset(int(overflow-1)).Limit(1).Pluck("id", &boundary).Error; err != nil || len(boundary) == 0 {
		return err
	}
	return tx.Where(diagnosticOwnerWhere, kind, id).Where("id <= ?", boundary[0]).Delete(&models.DiagnosticEvent{}).Error
}

func (s *SandboxService) sampleDiagnostic(ctx context.Context, id uint) {
	lock := &s.diagnostics.locks[id%uint(len(s.diagnostics.locks))]
	if !lock.TryLock() {
		return
	}
	defer lock.Unlock()
	var row models.Sandbox
	err := s.db.WithContext(ctx).Take(&row, id).Error
	if err == nil && row.Purpose == SandboxPurposeSolo {
		gateway := row.Name
		if row.Status == "creating" || row.Status == "pulling" {
			gateway = ""
		}
		if err := s.diagnosticInstance(ctx, &row, gateway); err != nil {
			return
		}
		if row.Status == "running" {
			s.mu.Lock()
			live := s.live[id]
			var guest *sandbox.Sandbox
			if live != nil {
				guest = live.sb
			}
			s.mu.Unlock()
			s.collectDiagnosticRuntime(ctx, id, guest)
		}
	}
	s.collectDiagnosticGateway(ctx, id)
}

func (s *SandboxService) collectDiagnosticGateway(ctx context.Context, id uint) {
	for range 5 {
		var instance models.DiagnosticSandbox
		if err := s.db.WithContext(ctx).Where("owner_kind = ?", models.DiagnosticOwnerSolo).Take(&instance, "sandbox_id = ?", id).Error; err != nil || instance.GatewayID == "" {
			return
		}
		page, err := s.mgr.DiagnosticEvents(ctx, instance.GatewayID, instance.GatewayCursor)
		if err != nil {
			status := "failed"
			switch {
			case errors.Is(err, sandbox.ErrDiagnosticEventsUnsupported):
				status = "not_supported"
			case errors.Is(err, context.DeadlineExceeded):
				status = "timeout"
			}
			s.updateDiagnosticState(id, "gateway_state", status)
			return
		}
		if err := recordGatewayDiagnostics(ctx, s.db, instance, page); err != nil || !page.HasMore || page.Next <= instance.GatewayCursor {
			return
		}
	}
}

// Gateway event identity and the monotonic checkpoint both survive retries.
func recordGatewayDiagnostics(ctx context.Context, db *gorm.DB, instance models.DiagnosticSandbox, page sandbox.GatewayDiagnosticPage) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockDiagnosticOwner(tx.Clauses(clause.Locking{Strength: "UPDATE"}), instance.OwnerKind, instance.OwnerID); err != nil {
			return err
		}
		var current models.DiagnosticSandbox
		if err := tx.Where(diagnosticOwnerWhere, instance.OwnerKind, instance.OwnerID).Take(&current, "sandbox_id = ? AND gateway_id = ?", instance.SandboxID, instance.GatewayID).Error; err != nil {
			return err
		}
		var batch []models.DiagnosticEvent
		next := current.GatewayCursor
		provider := current.ProviderInstance
		for _, item := range page.Events {
			if item.ID <= current.GatewayCursor || item.At.IsZero() || diagnostics.ID(item.Kind) == "" {
				continue
			}
			eventID := item.ID
			instanceID := diagnostics.ID(item.Instance)
			if provider != "" && instanceID != "" && instanceID != provider {
				batch = append(batch, models.DiagnosticEvent{OwnerKind: instance.OwnerKind, OwnerID: instance.OwnerID, SandboxID: instance.SandboxID,
					At: item.At.UTC(), Source: "platform.trace", Kind: "sandbox.provider_instance_changed", Level: "warn",
					Instance: instanceID, PriorInstance: provider, RequestID: diagnostics.ID(item.RequestID)})
			}
			if instanceID != "" {
				provider = instanceID
			}
			batch = append(batch, models.DiagnosticEvent{
				OwnerKind: instance.OwnerKind, OwnerID: instance.OwnerID, SandboxID: instance.SandboxID, GatewayID: &eventID, At: item.At.UTC(),
				Source: "gateway.events", Kind: item.Kind, RequestID: diagnostics.ID(item.RequestID), Instance: instanceID,
				Status: diagnostics.ID(item.To), Previous: diagnostics.ID(item.From),
			})
			next = max(next, item.ID)
		}
		var added int64
		if len(batch) > 0 {
			insert := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(batch, 100)
			if insert.Error != nil {
				return insert.Error
			}
			added = insert.RowsAffected
		}
		pruned := current.GatewayPruned
		if page.PrunedThrough > current.GatewayCursor {
			pruned = max(pruned, page.PrunedThrough)
			next = max(next, pruned)
		}
		updates := map[string]any{
			"gateway_cursor": next, "gateway_pruned": pruned, "gateway_state": "available",
			"provider_instance": provider,
		}
		if !page.HasMore {
			updates["last_gateway_at"] = time.Now().UTC()
		}
		for _, event := range batch {
			switch event.Status {
			case "running":
				updates["unavailable_at"] = nil
			case "stopped", "exited", "deleted", "not_found":
				if event.Kind == "status.observed_change" || event.Kind == "stop.released" || event.Kind == "destroy.done" {
					updates["unavailable_at"] = event.At
				}
			}
		}
		if err := tx.Model(&current).Updates(updates).Error; err != nil {
			return err
		}
		return pruneDiagnosticEvents(tx, instance.OwnerKind, instance.OwnerID, added)
	})
}

func (s *SandboxService) updateDiagnosticState(id uint, column, state string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := s.db.WithContext(ctx).Model(&models.DiagnosticSandbox{}).
		Where("sandbox_id = ?", id).UpdateColumn(column, state).Error; err != nil {
		log.Warn().Msg("update diagnostic coverage failed")
	}
}

func (s *SandboxService) collectDiagnosticRuntime(ctx context.Context, id uint, guest *sandbox.Sandbox) {
	if guest == nil {
		return
	}
	var instance models.DiagnosticSandbox
	if err := s.db.WithContext(ctx).Take(&instance, "sandbox_id = ?", id).Error; err != nil {
		return
	}
	var streams []models.DiagnosticStream
	if err := s.db.WithContext(ctx).Where("sandbox_id = ?", id).Find(&streams).Error; err != nil {
		return
	}
	cursors := make(map[string]int64, len(streams))
	for _, stream := range streams {
		cursors[stream.Stream] = stream.Offset
	}
	page, err := guest.ReadRuntimeDiagnostics(ctx, cursors)
	switch {
	case err != nil:
		status := "failed"
		if errors.Is(err, context.DeadlineExceeded) {
			status = "timeout"
		}
		s.updateDiagnosticState(id, "runtime_state", status)
	case page.Missing:
		s.updateDiagnosticState(id, "runtime_state", "not_supported")
	default:
		s.saveDiagnosticRuntime(ctx, instance, cursors, page)
	}
}

func (s *SandboxService) saveDiagnosticRuntime(ctx context.Context, instance models.DiagnosticSandbox, cursors map[string]int64, page sandbox.RuntimeDiagnosticPage) {
	mask, known := s.diagnosticRedactor(instance.SandboxID)
	at := time.Now().UTC()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockDiagnosticOwner(tx.Clauses(clause.Locking{Strength: "UPDATE"}), instance.OwnerKind, instance.OwnerID); err != nil {
			return err
		}
		for _, block := range page.Blocks {
			if err := saveDiagnosticBlock(tx, instance, block, cursors, mask, known, at); err != nil {
				return err
			}
		}
		return tx.Model(&instance).Updates(map[string]any{"last_runtime_at": at, "runtime_state": "available"}).Error
	})
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		log.Warn().Msg("write sandbox runtime diagnostics failed")
	}
}

func (s *SandboxService) archiveSoloDiagnostics(ctx context.Context, row *models.Sandbox, guest *sandbox.Sandbox, destroying bool) {
	if row.Purpose != SandboxPurposeSolo {
		return
	}
	// The final activity check and provider stop keep their own time budget.
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < 20*time.Second {
		return
	}
	budget := time.Second
	if destroying {
		budget = 5 * time.Second
	}
	work, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	if s.diagnostics != nil {
		lock := &s.diagnostics.locks[row.ID%uint(len(s.diagnostics.locks))]
		if lock.TryLock() {
			read, stop := context.WithTimeout(work, budget/2)
			s.collectDiagnosticRuntime(read, row.ID, guest)
			stop()
			lock.Unlock()
		}
	}
	if destroying {
		s.archiveLog(work, row.Name)
	} else if s.diagnostics != nil {
		// A pause preserves its own diagnostic tail. The full log viewer
		// snapshot is archived on destruction, as for other sandboxes.
		const tail = 256
		out, err := s.mgr.Logs(work, row.Name, tail)
		if err != nil {
			s.traceSoloSandbox(ctx, row, "sandbox.container_archive_failed", "failed")
		} else if strings.TrimSpace(out) != "" {
			s.saveDiagnosticContainer(work, row, out, strings.Count(out, "\n") >= tail-1)
		}
	}
	s.scheduleDiagnostic(row.ID)
}
