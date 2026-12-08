package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/cocofhu/grasp/internal/models"
	runapi "github.com/cocofhu/grasp/internal/run/api"
	"github.com/cocofhu/grasp/internal/run/internal/store"
	"github.com/cocofhu/grasp/internal/run/workspaceowner"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	gormDialectPostgres = "postgres"
	gormDialectSqlite   = "sqlite"
	gormDialectMysql    = "mysql"
)

const runStartSortTime = "CASE WHEN status = ? THEN created_at ELSE started_at END"

// defaultRunListOrder is the production default: hybrid time DESC + id DESC.
// Queued runs use created_at; all others use started_at.
// Claim order (Priority → remaining human_gate → FIFO) is independent — do not
// change this clause to mirror claim (Demo s4 / clarified f7).
const defaultRunListOrder = runStartSortTime + " DESC, id DESC"

// runListOrderBy maps whitelist sort/order to a fixed ORDER BY clause.
// sort and order must both be valid as a pair; otherwise the default order is used.
// Never concatenates raw user input into SQL identifiers.
func runListOrderBy(sort, order string) clause.Expr {
	sort = strings.TrimSpace(sort)
	order = strings.ToLower(strings.TrimSpace(order))
	expr := clause.Expr{SQL: defaultRunListOrder, Vars: []any{models.RunStatusQueued}}
	var dir string
	switch models.RunListOrder(order) {
	case models.RunListOrderAsc:
		dir = "ASC"
	case models.RunListOrderDesc:
		dir = "DESC"
	default:
		return expr
	}
	switch models.RunListSort(sort) {
	case models.RunListSortStartedAt:
		expr.SQL = runStartSortTime + " " + dir + ", id DESC"
	case models.RunListSortPriority:
		return clause.Expr{SQL: "priority " + dir + ", id DESC"}
	case models.RunListSortLastActivity:
		expr.SQL = "COALESCE(last_activity_at, " + runStartSortTime + ") " + dir + ", id DESC"
	}
	return expr
}

var (
	// ErrRunNotFound is returned when Delete targets a missing run id.
	ErrRunNotFound = errors.New("run not found")
	// ErrRunNotDeletable is returned when the run status is outside
	// the terminal set (queued/running/waiting_human, etc.).
	ErrRunNotDeletable = errors.New("cannot delete run: only completed, failed or cancelled runs can be deleted")
)

// Service assembles run views from the underlying tables.
type Service struct{ db *gorm.DB }

// New builds the service.
func New(db *gorm.DB) *Service { return &Service{db: db} }

// CountByStatus reads the number of runs with the given status.
func (s *Service) CountByStatus(ctx context.Context, status models.RunStatus) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&models.Run{}).Where("status = ?", status).Count(&count).Error
	return count, err
}

func applyRunTagsFilter(q *gorm.DB, column string, tags []string) *gorm.DB {
	for _, tag := range tags {
		switch q.Dialector.Name() {
		case gormDialectMysql:
			candidate, _ := json.Marshal(tag)
			q = q.Where("JSON_CONTAINS(COALESCE("+column+", JSON_ARRAY()), ?, '$')", string(candidate))
		case gormDialectPostgres:
			candidate, _ := json.Marshal([]string{tag})
			q = q.Where("CAST(NULLIF("+column+", '') AS jsonb) @> CAST(? AS jsonb)", string(candidate))
		default:
			q = q.Where("EXISTS (SELECT 1 FROM json_each(COALESCE("+column+", '[]')) WHERE value = ?)", tag)
		}
	}
	return q
}

func (s *Service) listQuery(statuses []models.RunStatus, wf string, tags []string) *gorm.DB {
	q := s.db.Model(&models.Run{})
	if len(statuses) > 0 {
		q = q.Where("status IN ?", statuses)
	}
	if wf != "" {
		q = q.Where("workflow_id = ?", wf)
	}
	q = applyRunTagsFilter(q, "runs.tags", tags)
	return q
}

// List returns runs, newest first by default. Queued runs have zero StartedAt
// (waiting time is excluded from duration), so they sort by created_at; all
// other statuses sort by started_at. Optional statuses (OR) and wf filter
// with AND semantics.
//
// Optional trailing sortOrder is [sort, order]. Allowed sort: started_at|priority;
// allowed order: asc|desc. Both must be valid as a pair; otherwise the default
// hybrid-time DESC + id DESC is kept. Omitted args keep the default.
func (s *Service) List(statuses []models.RunStatus, wf string, sortOrder ...string) []models.Run {
	return s.ListByTags(statuses, wf, nil, sortOrder...)
}

func (s *Service) ListByTags(statuses []models.RunStatus, wf string, tags []string, sortOrder ...string) []models.Run {
	sort, order := parseSortOrderArgs(sortOrder)
	var runs []models.Run
	if err := s.listQuery(statuses, wf, tags).
		Order(clause.OrderBy{Expression: runListOrderBy(sort, order)}).
		Find(&runs).Error; err != nil {
		log.Error().Err(err).Str("workflow_id", wf).Msg("list runs failed")
	}
	return runs
}

// ListPage returns a page of runs plus the total matching count.
// Optional trailing sortOrder is [sort, order]; see List for whitelist rules.
func (s *Service) ListPage(statuses []models.RunStatus, wf string, page, pageSize int, sortOrder ...string) ([]models.Run, int64, error) {
	return s.ListPageByTags(statuses, wf, nil, page, pageSize, sortOrder...)
}

// ListPageByTags is ListPage with a tag filter. A database error is returned
// rather than an empty page, so an unreadable store is not shown as "no runs".
func (s *Service) ListPageByTags(statuses []models.RunStatus, wf string, tags []string, page, pageSize int, sortOrder ...string) ([]models.Run, int64, error) {
	sort, order := parseSortOrderArgs(sortOrder)
	q := s.listQuery(statuses, wf, tags)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count runs: %w", err)
	}
	var runs []models.Run
	offset := (page - 1) * pageSize
	if err := q.Order(clause.OrderBy{Expression: runListOrderBy(sort, order)}).
		Limit(pageSize).Offset(offset).Find(&runs).Error; err != nil {
		return nil, 0, fmt.Errorf("list runs: %w", err)
	}
	return runs, total, nil
}

// Ping checks the database is reachable and the runs table is readable.
func (s *Service) Ping(ctx context.Context) error {
	sqlDB, err := s.db.DB()
	if err != nil {
		return err
	}
	if err := sqlDB.PingContext(ctx); err != nil {
		return err
	}
	var n int64
	return s.db.WithContext(ctx).Raw("SELECT 1 FROM runs LIMIT 1").Scan(&n).Error
}

func parseSortOrderArgs(sortOrder []string) (sort, order string) {
	if len(sortOrder) >= 1 {
		sort = sortOrder[0]
	}
	if len(sortOrder) >= 2 {
		order = sortOrder[1]
	}
	return sort, order
}

// Get returns a single run.
func (s *Service) Get(id string) (models.Run, bool) {
	var run models.Run
	if err := s.db.First(&run, "id = ?", id).Error; err != nil {
		return models.Run{}, false
	}
	return run, true
}

// States returns the per-node StateRun records for a run.
func (s *Service) States(runID string) []models.StateRun {
	var states []models.StateRun
	// Ordered oldest→newest per node so callers can treat the last row for a
	// node as its latest execution and build an in-order execution history.
	s.db.Where("run_id = ?", runID).Order("iteration asc, id asc").Find(&states)
	return states
}

// TaskStates returns the run's StateRuns in execution order (id asc) with
// only the columns task previews need (no events / snapshots / MCP calls).
func (s *Service) TaskStates(runID string) []models.StateRun {
	var states []models.StateRun
	s.db.Select("id", "run_id", "node_id", "node_type", "iteration", "status", "outputs", "vars_before").
		Where("run_id = ?", runID).Order("id asc").Find(&states)
	return states
}

// StateRun returns one node's persisted record (used as the event-log fallback
// once the live sandbox is gone).
func (s *Service) StateRun(runID, nodeID string) (models.StateRun, bool) {
	var sr models.StateRun
	// Latest execution of the node (a node may have several after loop-backs).
	if err := s.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&sr).Error; err != nil {
		return models.StateRun{}, false
	}
	return sr, true
}

// Variables returns the live global variable values for a run.
func (s *Service) Variables(runID string) []runapi.Variable {
	var rows []models.RunVariable
	s.db.Where("run_id = ?", runID).Find(&rows)
	if rows == nil {
		return nil
	}
	variables := make([]runapi.Variable, len(rows))
	for i, row := range rows {
		variables[i] = runapi.Variable{
			RunID: row.RunID, Name: row.Name, Type: string(row.Type),
			Value: row.Value, Secret: row.Secret,
		}
	}
	return variables
}

// PendingGate returns the unresolved gate for a run, if any. Terminal runs
// (completed / failed / cancelled) never surface a pending gate: once a run ends
// any dangling gate is not actionable, so a stale row must not appear as an open
// approval on the run detail (the engine also supersedes such gates on finish).
// Gates whose node has already left waiting_human are also excluded.
func (s *Service) PendingGate(runID string) (models.Gate, bool) {
	var g models.Gate
	if err := pendingGateScope(s.db).
		Where("gates.run_id = ?", runID).
		Order("gates.iteration desc, gates.id desc").First(&g).Error; err != nil {
		return models.Gate{}, false
	}
	return g, true
}

// Conversation returns the react conversation the run is currently at: the
// active (not-done) dialogue if the run is paused awaiting human input,
// otherwise the most recent completed one. A run may accumulate several react
// conversations (one per react node); returning the oldest would strand the
// user on a finished dialogue while a later react node waits for a reply.
func (s *Service) Conversation(runID string) (models.ReactConversation, bool) {
	var conv models.ReactConversation
	if err := s.db.Where("run_id = ? AND done = ?", runID, false).
		Order("id desc").First(&conv).Error; err == nil {
		return conv, true
	}
	if err := s.db.Where("run_id = ?", runID).Order("id desc").First(&conv).Error; err != nil {
		return models.ReactConversation{}, false
	}
	return conv, true
}

// Conversations returns every react conversation accumulated by a run (one per
// react node), so the UI can render each react node's own dialogue history
// rather than only the run's current one.
func (s *Service) Conversations(runID string) []models.ReactConversation {
	var convs []models.ReactConversation
	s.db.Where("run_id = ?", runID).Order("id asc").Find(&convs)
	return convs
}

// LatestNodeConversation reads the last visit for a node regardless of its state.
func (s *Service) LatestNodeConversation(runID, nodeID string) *models.ReactConversation {
	var conversation models.ReactConversation
	if err := s.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&conversation).Error; err != nil {
		return nil
	}
	return &conversation
}

// RunTags returns every distinct run tag.
func (s *Service) RunTags() []string {
	var rows []models.Run
	s.db.Model(&models.Run{}).Select("tags").Find(&rows)
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, row := range rows {
		for _, tag := range row.Tags {
			if tag == "" {
				continue
			}
			if _, ok := seen[tag]; ok {
				continue
			}
			seen[tag] = struct{}{}
			out = append(out, tag)
		}
	}
	sort.Strings(out)
	return out
}

// Delete permanently removes a completed/failed/cancelled run and its
// associated rows so the run no longer appears in lists/details or related UI
// entry points. Active (queued/running/waiting_human) runs are rejected with
// ErrRunNotDeletable. Missing runs return ErrRunNotFound. Does not touch
// WorkflowDef, WorkflowVersion, or WorkflowAPIKey.
func (s *Service) Delete(id string) error {
	run, ok := s.Get(id)
	if !ok {
		return ErrRunNotFound
	}
	if err := rejectIfNotDeletable(run.Status); err != nil {
		return err
	}

	return s.db.Transaction(func(tx *gorm.DB) error {
		// Re-check inside the transaction so a status change between the
		// pre-check and delete is rejected atomically; a concurrent delete
		// surfaces as not-found.
		var current models.Run
		if err := tx.First(&current, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrRunNotFound
			}
			return err
		}
		if err := rejectIfNotDeletable(current.Status); err != nil {
			return err
		}

		for _, m := range []any{
			&models.StateRun{},
			&models.RunVariable{},
			&models.Artifact{},
			&models.Gate{},
			&models.ReactConversation{},
			&store.RunReference{},
			&models.PreviewIssue{},
			&models.RunPreviewPort{},
			&models.SandboxLog{},
			&models.Sandbox{},
		} {
			if err := tx.Where("run_id = ?", id).Delete(m).Error; err != nil {
				return err
			}
		}
		if err := workspacechanges.Deletion(tx, workspaceowner.Lock).DeleteOwner(tx.Statement.Context, changesapi.RunOwner, id); err != nil {
			return err
		}
		return tx.Delete(&models.Run{}, "id = ?", id).Error
	})
}

// DeleteRun permits only the terminal statuses (completed, failed, cancelled).
func rejectIfNotDeletable(status models.RunStatus) error {
	if status.IsTerminal() {
		return nil
	}
	switch status {
	case models.RunStatusQueued, models.RunStatusRunning, models.RunStatusWaitingHuman:
		return fmt.Errorf("%w: cancel or wait until the run ends (status %q)", ErrRunNotDeletable, status)
	default:
		// unexpected non-deletable status
		return fmt.Errorf("%w (status %q)", ErrRunNotDeletable, status)
	}
}
