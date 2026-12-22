// Package store persists and queries records owned by the audit module.
package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/plugins/identity/audit/api"
	auditschema "github.com/cocofhu/grasp/plugins/identity/audit/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

const postgresDialect = "postgres"

type Store struct{ db database.Handle }

func New(db *gorm.DB) *Store { return &Store{db: database.NewHandle(db)} }

func (s *Store) Insert(ctx context.Context, event api.Event, createdAt time.Time) error {
	row := auditschema.AuditEvent{
		ID: event.ID, OccurredAt: event.OccurredAt, Actor: event.Actor,
		Unattributable: event.Unattributable, CallerKind: models.CallerKind(event.CallerKind),
		Action: event.Action, ResourceType: event.ResourceType, ResourceID: event.ResourceID,
		SessionID: event.SessionID, Outcome: models.AuditOutcome(event.Outcome),
		Summary: event.Summary, Payload: event.Payload, CreatedAt: createdAt,
	}
	return s.db.For(ctx).WithContext(ctx).Create(&row).Error
}

func events(rows []auditschema.AuditEvent) []api.Event {
	out := make([]api.Event, 0, len(rows))
	for _, row := range rows {
		out = append(out, api.Event{
			ID: row.ID, TenantID: row.TenantID, OccurredAt: row.OccurredAt, Actor: row.Actor,
			Unattributable: row.Unattributable, CallerKind: string(row.CallerKind),
			Action: row.Action, ResourceType: row.ResourceType, ResourceID: row.ResourceID,
			Resource: resourceLabel(row.ResourceType, row.ResourceID), SessionID: row.SessionID,
			Outcome: string(row.Outcome), Summary: row.Summary, Payload: row.Payload,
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
	q := s.applyFilter(db.Model(&auditschema.AuditEvent{}), f)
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
	var items []auditschema.AuditEvent
	err := s.applyFilter(db.Model(&auditschema.AuditEvent{}), f).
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
	base := s.applyFilter(db.Model(&auditschema.AuditEvent{}), f)
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return empty, err
	}
	var mcp int64
	if err := s.applyFilter(db.Model(&auditschema.AuditEvent{}), f).
		Where("action = ? OR action"+auditLikeClause(db), models.AuditActionMCPCall, "mcp.%").
		Count(&mcp).Error; err != nil {
		return empty, err
	}
	var fail int64
	if err := s.applyFilter(db.Model(&auditschema.AuditEvent{}), f).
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
	var items []auditschema.AuditEvent
	err := s.applyFilter(s.db.For(context.Background()).Model(&auditschema.AuditEvent{}), f).
		Order("occurred_at desc, id desc").
		Limit(limit).
		Find(&items).Error
	if err != nil {
		return nil, err
	}
	return events(items), nil
}

// ListFacets returns Session list (time window) and resources for an optional Session.
func (s *Store) ListFacets(f api.Filter) (api.Facets, error) {
	empty := api.Facets{
		Sessions:  []api.FacetSession{},
		Resources: []api.FacetResource{},
	}
	if s == nil || s.db.For(context.Background()) == nil {
		return empty, fmt.Errorf("audit unavailable")
	}
	base := api.Filter{From: f.From, To: f.To}

	sessions, err := s.listFacetSessions(base)
	if err != nil {
		return empty, err
	}

	scope := base
	scope.SessionID = strings.TrimSpace(f.SessionID)
	resources, err := s.listFacetResources(scope)
	if err != nil {
		return empty, err
	}

	return api.Facets{
		Sessions: sessions, Resources: resources,
	}, nil
}

func (s *Store) listFacetSessions(base api.Filter) ([]api.FacetSession, error) {
	var events []auditschema.AuditEvent
	// Newest-first scan then de-dupe: avoids dialect issues with MAX()+Scan into time.Time.
	err := s.applyFilter(s.db.For(context.Background()).Model(&auditschema.AuditEvent{}), base).
		Where("session_id <> ''").
		Select("session_id, occurred_at").
		Order("occurred_at desc").
		Limit(3000).
		Find(&events).Error
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := make([]api.FacetSession, 0)
	for _, ev := range events {
		id := strings.TrimSpace(ev.SessionID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		session := api.FacetSession{SessionID: id, Label: ev.OccurredAt.Local().Format("2006-01-02 15:04") + " · " + shortSessionID(id)}
		session.Failed, session.MCP = s.sessionFacetOutcome(base, id)
		out = append(out, session)
	}
	return out, nil
}

func shortSessionID(id string) string {
	id = strings.TrimPrefix(id, conversationwire.IDPrefix)
	return id[:min(len(id), 8)]
}

func (s *Store) sessionFacetOutcome(base api.Filter, sessionID string) (failed, hasMCP bool) {
	f := base
	f.SessionID = sessionID
	var mcp, fail int64
	db := s.db.For(context.Background())
	_ = s.applyFilter(db.Model(&auditschema.AuditEvent{}), f).
		Where("action = ? OR action"+auditLikeClause(db), models.AuditActionMCPCall, "mcp.%").
		Count(&mcp).Error
	_ = s.applyFilter(db.Model(&auditschema.AuditEvent{}), f).
		Where("outcome = ?", models.AuditOutcomeFail).
		Count(&fail).Error
	return fail > 0, mcp > 0
}

func (s *Store) listFacetResources(f api.Filter) ([]api.FacetResource, error) {
	type resRow struct {
		ResourceType string
		ResourceID   string
	}
	var rows []resRow
	resQ := s.applyFilter(s.db.For(context.Background()).Model(&auditschema.AuditEvent{}), f).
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
	if sessionID := strings.TrimSpace(f.SessionID); sessionID != "" {
		q = q.Where("session_id = ?", sessionID)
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
