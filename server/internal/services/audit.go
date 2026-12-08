package services

import (
	"time"

	"github.com/cocofhu/grasp/internal/audit"
	"github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

// AuditService binds legacy callers to the audit module during composition migration.
type AuditService audit.Service

type AuditActor = api.Actor
type AuditListFilter = api.Filter

// AuditRecord adapts the legacy typed enums to the audit module contract.
type AuditRecord struct {
	Actor        AuditActor
	CallerKind   models.CallerKind // empty → inferred from Actor
	Action       string
	ResourceType string
	ResourceID   string
	RunID        string // first-class; empty → inferred from resource/payload
	NodeID       string // first-class; empty → inferred from payload
	Outcome      models.AuditOutcome
	Summary      string
	Payload      map[string]any
	OccurredAt   time.Time // zero → now
}

func NewAuditService(db *gorm.DB) *AuditService { return (*AuditService)(audit.New(db)) }

func ActorFromUsername(username string) AuditActor { return audit.ActorFromUsername(username) }

func SystemActor() AuditActor { return audit.SystemActor() }

func (s *AuditService) Record(rec AuditRecord) {
	(*audit.Service)(s).Record(api.Record{
		Actor: rec.Actor, CallerKind: string(rec.CallerKind), Action: rec.Action,
		ResourceType: rec.ResourceType, ResourceID: rec.ResourceID, RunID: rec.RunID,
		NodeID: rec.NodeID, Outcome: string(rec.Outcome), Summary: rec.Summary,
		Payload: rec.Payload, OccurredAt: rec.OccurredAt,
	})
}

func (s *AuditService) ListPage(f api.Filter) ([]api.Event, int64, error) {
	return (*audit.Service)(s).ListPage(f)
}

func (s *AuditService) CountStats(f api.Filter) (api.Stats, error) {
	return (*audit.Service)(s).CountStats(f)
}

func (s *AuditService) ListAllMatching(f api.Filter, limit int) ([]api.Event, error) {
	return (*audit.Service)(s).ListAllMatching(f, limit)
}

func (s *AuditService) ListFacets(f api.Filter) (api.Facets, error) {
	return (*audit.Service)(s).ListFacets(f)
}

func MaskSandboxEnvForAudit(env []models.EnvEntry) []map[string]any {
	return audit.MaskSandboxEnvForAudit(env)
}
