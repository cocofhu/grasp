// Package audit records and reads append-only workspace audit events.
package audit

import (
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/audit/internal/store"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

const systemUsername = "system"

// Service applies audit recording rules and delegates database access to its store.
type Service struct{ rows *store.Store }

var _ api.Recorder = (*Service)(nil)
var _ api.Reader = (*Service)(nil)

func New(db *gorm.DB) *Service {
	if db == nil {
		return &Service{}
	}
	return &Service{rows: store.New(db)}
}

func (s *Service) readStore() *store.Store {
	if s == nil {
		return nil
	}
	return s.rows
}

func (s *Service) ListPage(f api.Filter) ([]api.Event, int64, error) {
	return s.readStore().ListPage(f)
}

func (s *Service) CountStats(f api.Filter) (api.Stats, error) {
	return s.readStore().CountStats(f)
}

func (s *Service) ListAllMatching(f api.Filter, limit int) ([]api.Event, error) {
	return s.readStore().ListAllMatching(f, limit)
}

func (s *Service) ListFacets(f api.Filter) (api.Facets, error) {
	return s.readStore().ListFacets(f)
}

// ActorFromUsername returns a real user when username is non-empty; otherwise
// system + unattributable. Never fabricates a person name.
// Call sites attributing a signed-in member leave CallerKind empty so Record
// maps attributable users to CallerKindMember.
func ActorFromUsername(username string) api.Actor {
	u := strings.TrimSpace(username)
	if u == "" {
		return api.Actor{Username: systemUsername, Unattributable: true}
	}
	return api.Actor{Username: u, Unattributable: false}
}

// SystemActor is the canonical unattributable system operator.
func SystemActor() api.Actor {
	return api.Actor{Username: systemUsername, Unattributable: true}
}

// Record appends a masked audit event. Fail-open on DB errors.
func (s *Service) Record(rec api.Record) {
	if s == nil || s.rows == nil {
		return
	}
	actor := rec.Actor
	if strings.TrimSpace(actor.Username) == "" {
		actor = SystemActor()
	}
	outcome := models.AuditOutcome(rec.Outcome)
	if outcome != models.AuditOutcomeFail {
		outcome = models.AuditOutcomeOK
	}
	at := rec.OccurredAt
	if at.IsZero() {
		at = time.Now()
	}
	payload := MaskAuditPayload(rec.Payload)
	runID, nodeID := elevateRunNode(rec.RunID, rec.NodeID, rec.ResourceType, rec.ResourceID, payload)
	event := api.Event{
		ID:             "aud-" + uuid.NewString()[:12],
		OccurredAt:     at,
		Actor:          actor.Username,
		Unattributable: actor.Unattributable,
		CallerKind:     string(resolveCallerKind(models.CallerKind(rec.CallerKind), actor)),
		Action:         rec.Action,
		ResourceType:   rec.ResourceType,
		ResourceID:     rec.ResourceID,
		RunID:          runID,
		NodeID:         nodeID,
		Outcome:        string(outcome),
		Summary:        rec.Summary,
		Payload:        payload,
	}
	if err := s.rows.Insert(event, time.Now()); err != nil {
		log.Warn().Err(err).
			Str("action", rec.Action).
			Msg("audit write failed (fail-open)")
	}
}

func resolveCallerKind(explicit models.CallerKind, actor api.Actor) models.CallerKind {
	switch kind := models.CallerKind(strings.TrimSpace(string(explicit))); kind {
	case models.CallerKindMember, models.CallerKindAPIKey, models.CallerKindSystem, models.CallerKindExternal:
		return kind
	case models.CallerKindUnset:
	}
	if actor.Unattributable || actor.Username == "" || actor.Username == systemUsername {
		return models.CallerKindSystem
	}
	return models.CallerKindMember
}

func elevateRunNode(runID, nodeID, resourceType, resourceID string, payload map[string]any) (string, string) {
	runID = strings.TrimSpace(runID)
	nodeID = strings.TrimSpace(nodeID)
	if runID == "" && strings.EqualFold(strings.TrimSpace(resourceType), "run") {
		runID = strings.TrimSpace(resourceID)
	}
	if runID == "" {
		runID = payloadString(payload, "runId", "run_id", "RunID")
	}
	if nodeID == "" {
		nodeID = payloadString(payload, "nodeId", "node_id", "NodeID")
	}
	return runID, nodeID
}

func payloadString(p map[string]any, keys ...string) string {
	if p == nil {
		return ""
	}
	for _, k := range keys {
		if v, ok := p[k]; ok {
			switch t := v.(type) {
			case string:
				if s := strings.TrimSpace(t); s != "" {
					return s
				}
			}
		}
	}
	return ""
}
