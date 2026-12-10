// Package store persists and queries records owned by the audit module.
package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

const postgresDialect = "postgres"

type Store struct{ db database.Handle }

func New(db *gorm.DB) *Store { return &Store{db: database.NewHandle(db)} }

func (s *Store) Insert(event api.Event, createdAt time.Time) error {
	row := models.AuditEvent{
		ID: event.ID, OccurredAt: event.OccurredAt, Actor: event.Actor,
		Unattributable: event.Unattributable, CallerKind: models.CallerKind(event.CallerKind),
		Action: event.Action, ResourceType: event.ResourceType, ResourceID: event.ResourceID,
		RunID: event.RunID, NodeID: event.NodeID, Outcome: models.AuditOutcome(event.Outcome),
		Summary: event.Summary, Payload: event.Payload, CreatedAt: createdAt,
	}
	return s.db.For(context.Background()).Create(&row).Error
}

func events(rows []models.AuditEvent) []api.Event {
	out := make([]api.Event, 0, len(rows))
	for _, row := range rows {
		out = append(out, api.Event{
			ID: row.ID, OccurredAt: row.OccurredAt, Actor: row.Actor,
			Unattributable: row.Unattributable, CallerKind: string(row.CallerKind),
			Action: row.Action, ResourceType: row.ResourceType, ResourceID: row.ResourceID,
			Resource: resourceLabel(row.ResourceType, row.ResourceID), RunID: row.RunID,
			NodeID: row.NodeID, Outcome: string(row.Outcome), Summary: row.Summary, Payload: row.Payload,
		})
	}
	return out
}

func resourceLabel(kind, id string) string {
	if id == "" {
		return kind
	}
	if kind == "" {
		return id
	}
	return kind + "/" + id
}

// ListPage returns a page of audit events (newest first) plus total count.
func (s *Store) ListPage(f api.Filter) ([]api.Event, int64, error) {
	if s == nil || s.db.For(context.Background()) == nil {
		return nil, 0, fmt.Errorf("audit unavailable")
	}
	db := s.db.For(context.Background())
	q := s.applyFilter(db.Model(&models.AuditEvent{}), f)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page := f.Page
	if page < 1 {
		page = 1
	}
	size := f.PageSize
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	var items []models.AuditEvent
	err := s.applyFilter(db.Model(&models.AuditEvent{}), f).
		Order("occurred_at desc, id desc").
		Offset((page - 1) * size).
		Limit(size).
		Find(&items).Error
	if err != nil {
		return nil, 0, err
	}
	return events(items), total, nil
}

// CountStats returns total / MCP / fail counts for the filter.
func (s *Store) CountStats(f api.Filter) (api.Stats, error) {
	empty := api.Stats{}
	if s == nil || s.db.For(context.Background()) == nil {
		return empty, fmt.Errorf("audit unavailable")
	}
	db := s.db.For(context.Background())
	base := s.applyFilter(db.Model(&models.AuditEvent{}), f)
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return empty, err
	}
	var mcp int64
	if err := s.applyFilter(db.Model(&models.AuditEvent{}), f).
		Where("action = ? OR action"+auditLikeClause(db), models.AuditActionMCPCall, "mcp.%").
		Count(&mcp).Error; err != nil {
		return empty, err
	}
	var fail int64
	if err := s.applyFilter(db.Model(&models.AuditEvent{}), f).
		Where("outcome = ?", models.AuditOutcomeFail).
		Count(&fail).Error; err != nil {
		return empty, err
	}
	return api.Stats{Total: total, MCP: mcp, Fail: fail}, nil
}

// ListAllMatching returns all events matching the filter (capped) for export.
func (s *Store) ListAllMatching(f api.Filter, limit int) ([]api.Event, error) {
	if s == nil || s.db.For(context.Background()) == nil {
		return nil, fmt.Errorf("audit unavailable")
	}
	if limit <= 0 || limit > 5000 {
		limit = 5000
	}
	var items []models.AuditEvent
	err := s.applyFilter(s.db.For(context.Background()).Model(&models.AuditEvent{}), f).
		Order("occurred_at desc, id desc").
		Limit(limit).
		Find(&items).Error
	if err != nil {
		return nil, err
	}
	return events(items), nil
}

// ListFacets returns Run list (time window) and nodes/resources for an optional Run.
func (s *Store) ListFacets(f api.Filter) (api.Facets, error) {
	empty := api.Facets{
		Runs: []api.FacetRun{}, Nodes: []api.FacetNode{},
		Resources: []api.FacetResource{},
	}
	if s == nil || s.db.For(context.Background()) == nil {
		return empty, fmt.Errorf("audit unavailable")
	}
	base := api.Filter{From: f.From, To: f.To}

	runs, err := s.listFacetRuns(base)
	if err != nil {
		return empty, err
	}

	scope := base
	scope.RunID = strings.TrimSpace(f.RunID)
	nodes, err := s.listFacetNodes(scope)
	if err != nil {
		return empty, err
	}
	resources, err := s.listFacetResources(scope)
	if err != nil {
		return empty, err
	}

	return api.Facets{
		Runs: runs, Nodes: nodes, Resources: resources,
	}, nil
}

func (s *Store) listFacetRuns(base api.Filter) ([]api.FacetRun, error) {
	var events []models.AuditEvent
	// Newest-first scan then de-dupe: avoids dialect issues with MAX()+Scan into time.Time.
	err := s.applyFilter(s.db.For(context.Background()).Model(&models.AuditEvent{}), base).
		Where("run_id <> ''").
		Select("run_id, occurred_at").
		Order("occurred_at desc").
		Limit(3000).
		Find(&events).Error
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := make([]api.FacetRun, 0)
	for _, ev := range events {
		id := strings.TrimSpace(ev.RunID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		run := api.FacetRun{RunID: id, Label: ev.OccurredAt.Local().Format("2006-01-02 15:04") + " · " + shortRunID(id)}
		run.Failed, run.MCP = s.runFacetOutcome(base, id)
		out = append(out, run)
	}
	return out, nil
}

func shortRunID(id string) string {
	short := id
	if strings.HasPrefix(short, "run-") && len(short) > 4 {
		short = short[4:]
	}
	if len(short) > 8 {
		short = short[:8]
	}
	return short
}

func (s *Store) runFacetOutcome(base api.Filter, runID string) (failed, hasMCP bool) {
	f := base
	f.RunID = runID
	var mcp, fail int64
	db := s.db.For(context.Background())
	_ = s.applyFilter(db.Model(&models.AuditEvent{}), f).
		Where("action = ? OR action"+auditLikeClause(db), models.AuditActionMCPCall, "mcp.%").
		Count(&mcp).Error
	_ = s.applyFilter(db.Model(&models.AuditEvent{}), f).
		Where("outcome = ?", models.AuditOutcomeFail).
		Count(&fail).Error
	return fail > 0, mcp > 0
}

func (s *Store) listFacetNodes(f api.Filter) ([]api.FacetNode, error) {
	if strings.TrimSpace(f.RunID) == "" {
		return []api.FacetNode{}, nil
	}
	var ids []string
	err := s.applyFilter(s.db.For(context.Background()).Model(&models.AuditEvent{}), f).
		Where("node_id <> '' AND node_id <> ?", "run").
		Select("node_id").
		Group("node_id").
		Order("node_id asc").
		Pluck("node_id", &ids).Error
	if err != nil {
		return nil, err
	}
	out := make([]api.FacetNode, 0, len(ids))
	for _, id := range ids {
		out = append(out, api.FacetNode{NodeID: id, Label: id})
	}
	return out, nil
}

func (s *Store) listFacetResources(f api.Filter) ([]api.FacetResource, error) {
	type resRow struct {
		ResourceType string
		ResourceID   string
	}
	var rows []resRow
	resQ := s.applyFilter(s.db.For(context.Background()).Model(&models.AuditEvent{}), f).
		Where("resource_type <> '' OR resource_id <> ''").
		Select("resource_type, resource_id").
		Group("resource_type, resource_id").
		Order("resource_type asc, resource_id asc")
	if err := resQ.Find(&rows).Error; err != nil {
		return nil, err
	}
	resources := make([]api.FacetResource, 0, len(rows))
	for _, r := range rows {
		label := resourceLabel(r.ResourceType, r.ResourceID)
		resources = append(resources, api.FacetResource{
			ResourceType: r.ResourceType,
			ResourceID:   r.ResourceID,
			Resource:     label,
		})
	}
	return resources, nil
}

func auditLikeClause(db *gorm.DB) string {
	if db.Name() == postgresDialect {
		// Match SQLite's ASCII case folding and treat backslashes as text.
		return ` COLLATE "C" ILIKE ? ESCAPE ''`
	}
	return " LIKE ?"
}

func (s *Store) applyFilter(q *gorm.DB, f api.Filter) *gorm.DB {
	like := auditLikeClause(q)
	if f.From != nil {
		q = q.Where("occurred_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("occurred_at <= ?", *f.To)
	}
	if a := strings.TrimSpace(f.Actor); a != "" {
		q = q.Where("actor = ?", a)
	}
	if ck := strings.TrimSpace(f.CallerKind); ck != "" {
		q = q.Where("caller_kind = ?", ck)
	}
	if act := strings.TrimSpace(f.Action); act != "" {
		if strings.Contains(act, ".") {
			q = q.Where("action = ?", act)
		} else {
			q = q.Where("action = ? OR action"+like, act, act+".%")
		}
	}
	if runID := strings.TrimSpace(f.RunID); runID != "" {
		q = q.Where("run_id = ?", runID)
	}
	if nodeID := strings.TrimSpace(f.NodeID); nodeID != "" {
		q = q.Where("node_id = ?", nodeID)
	}
	resourceMatch := "resource_type" + like + " OR resource_id" + like + " OR summary" + like
	if res := strings.TrimSpace(f.Resource); res != "" {
		pattern := "%" + res + "%"
		if i := strings.Index(res, "/"); i > 0 {
			typ, id := res[:i], res[i+1:]
			q = q.Where("(resource_type = ? AND resource_id = ?) OR "+resourceMatch, typ, id, pattern, pattern, pattern)
		} else {
			q = q.Where(resourceMatch, pattern, pattern, pattern)
		}
	}
	if search := strings.TrimSpace(f.Search); search != "" {
		pattern := "%" + search + "%"
		q = q.Where(resourceMatch+" OR action"+like, pattern, pattern, pattern, pattern)
	}
	return q
}
