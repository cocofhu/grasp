// Package app applies the audit recording and read rules.
package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/plugins/identity/audit/api"
	"github.com/cocofhu/grasp/plugins/identity/audit/internal/store"
)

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

// Record logs an operational event that is independent of a business transaction.
func (s *Service) Record(rec api.Record) {
	if s == nil || s.rows == nil {
		return
	}
	if err := s.Append(context.Background(), rec); err != nil {
		log.Warn().Err(err).Str("action", rec.Action).Msg("audit write failed")
	}
}

// Append joins the supplied transaction. A failure vetoes the mutation that
// required the record, including revocation of previously active sessions.
func (s *Service) Append(ctx context.Context, rec api.Record) error {
	if s == nil || s.rows == nil {
		return errors.New("audit store unavailable")
	}
	actor := rec.Actor
	if strings.TrimSpace(actor.Username) == "" {
		actor = api.SystemActor()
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
	sessionID := elevateSession(rec.SessionID, rec.ResourceType, rec.ResourceID, payload)
	event := api.Event{
		ID:             "aud-" + uuid.NewString()[:12],
		OccurredAt:     at,
		Actor:          actor.Username,
		Unattributable: actor.Unattributable,
		CallerKind:     string(resolveCallerKind(models.CallerKind(rec.CallerKind), actor)),
		Action:         rec.Action,
		ResourceType:   rec.ResourceType,
		ResourceID:     rec.ResourceID,
		SessionID:      sessionID,
		Outcome:        string(outcome),
		Summary:        rec.Summary,
		Payload:        payload,
	}
	return s.rows.Insert(ctx, event, time.Now())
}

func resolveCallerKind(explicit models.CallerKind, actor api.Actor) models.CallerKind {
	switch kind := models.CallerKind(strings.TrimSpace(string(explicit))); kind {
	case models.CallerKindMember, models.CallerKindAPIKey, models.CallerKindSystem, models.CallerKindExternal:
		return kind
	case models.CallerKindUnset:
	}
	if actor.Unattributable || actor.Username == "" || actor.Username == api.SystemActor().Username {
		return models.CallerKindSystem
	}
	return models.CallerKindMember
}

func elevateSession(sessionID, resourceType, resourceID string, payload map[string]any) string {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" && strings.EqualFold(strings.TrimSpace(resourceType), "session") {
		sessionID = strings.TrimSpace(resourceID)
	}
	if sessionID == "" {
		sessionID = payloadString(payload, "sessionId", "session_id", "SessionID")
	}
	return sessionID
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
