package gateshare

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/sharefacts"
	"github.com/cocofhu/grasp/internal/share/internal/embed"
	sharestore "github.com/cocofhu/grasp/internal/share/internal/store"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// InboxShareStatus is the leak-free share-link chip DTO (no plaintext token).
type InboxShareStatus struct {
	State            models.ShareLinkState `json:"state"`
	TTLTier          string                `json:"ttlTier,omitempty"`
	PermissionPreset string                `json:"permissionPreset,omitempty"`
	ExpiresAt        *time.Time            `json:"expiresAt,omitempty"`
	RemainingSec     *int64                `json:"remainingSec,omitempty"`
	UsedAt           *time.Time            `json:"usedAt,omitempty"`
	RevokedAt        *time.Time            `json:"revokedAt,omitempty"`
	CanCreate        bool                  `json:"canCreate"`
	CanManage        bool                  `json:"canManage"`
	HasPass          bool                  `json:"hasPass"`
	HasFail          bool                  `json:"hasFail"`
}

// CreateResult is returned only to the management surface (may include fragment URL).
type CreateResult struct {
	ID               string                `json:"id"`
	URL              string                `json:"url"`
	TTLTier          string                `json:"ttlTier"`
	PermissionPreset string                `json:"permissionPreset"`
	ExpiresAt        time.Time             `json:"expiresAt"`
	State            models.ShareLinkState `json:"state"`
}

// LookupResult is a validated share link plus its bound instance (no plaintext token).
// Gate is populated for human_gate; review rows leave Gate zero-value.
type LookupResult struct {
	Link sharestore.GateShareLink
	Kind models.ShareLinkKind
	Gate sharefacts.Gate
	Run  sharefacts.Run
	Node *models.Node
}

func normalizeShareKind(kind models.ShareLinkKind) models.ShareLinkKind {
	if models.ShareLinkKind(strings.TrimSpace(string(kind))) == models.ShareLinkKindReview {
		return models.ShareLinkKindReview
	}
	return models.ShareLinkKindHumanGate
}

func gateIDPtr(id uint) *uint {
	if id == 0 {
		return nil
	}
	v := id
	return &v
}

// LinkInvalidationHook is notified with token hashes when share links are
// revoked/consumed so preview tickets and live sessions can be cut.
type LinkInvalidationHook func(tokenHashes []string)

// Service manages GateShareLink lifecycle.
type Service struct {
	db           database.Handle
	runs         RunReader
	gates        GateReader
	reviews      ReviewReader
	audit        AuditSink
	onInvalidate LinkInvalidationHook
	embedLookup  EmbedLookup
}

// EmbedRef is what a chat-drawer bearer token stands for: the share link it
// was minted from, or (logged-in drawer) the run/node review session itself.
type EmbedRef struct {
	ShareTokenHash string
	RunID          string
	NodeID         string
	ExpiresAt      time.Time
}

// EmbedLookup resolves a chat-drawer bearer token.
type EmbedLookup func(token string) (EmbedRef, bool)

// SetEmbedLookup lets LookupByToken accept drawer bearer tokens.
func (s *Service) SetEmbedLookup(f EmbedLookup) {
	if s == nil {
		return
	}
	s.embedLookup = f
}

// ValidCredentialShape accepts a share token or a drawer bearer token. Only
// chat endpoints use it; decide / ticket endpoints keep ValidTokenShape so a
// drawer token can never approve or mint further credentials.
func ValidCredentialShape(s string) bool {
	return ValidTokenShape(s) || embed.IsSessionToken(s)
}

// NewService builds the share-link service.
func NewService(db *gorm.DB, readers RunReaders, audit AuditSink) *Service {
	return &Service{db: database.NewHandle(db), runs: readers.Runs, gates: readers.Gates, reviews: readers.Reviews, audit: audit}
}

// SetInvalidationHook registers a callback invoked after links are revoked.
func (s *Service) SetInvalidationHook(h LinkInvalidationHook) {
	if s == nil {
		return
	}
	s.onInvalidate = h
}

func (s *Service) notifyInvalidated(tokenHashes []string) {
	if s == nil || s.onInvalidate == nil || len(tokenHashes) == 0 {
		return
	}
	s.onInvalidate(tokenHashes)
}

func (s *Service) pluckTokenHashes(where string, args ...any) []string {
	if s == nil || s.db.For(context.Background()) == nil {
		return nil
	}
	var hashes []string
	_ = s.db.For(context.Background()).Model(&sharestore.GateShareLink{}).Where(where, args...).Pluck("token_hash", &hashes).Error
	return hashes
}

func newShareID() string {
	return "gsl-" + uuid.NewString()[:12]
}

func linkState(link *sharestore.GateShareLink, now time.Time) models.ShareLinkState {
	if link == nil || link.ID == "" {
		return models.ShareLinkStateNone
	}
	if link.UsedAt != nil {
		return models.ShareLinkStateUsed
	}
	if link.RevokedAt != nil {
		return models.ShareLinkStateRevoked
	}
	if !link.ExpiresAt.After(now) {
		return models.ShareLinkStateExpired
	}
	return models.ShareLinkStateActive
}

func (s *Service) latestLink(runID, nodeID string, iteration int, kind models.ShareLinkKind) (*sharestore.GateShareLink, error) {
	var link sharestore.GateShareLink
	q := s.db.For(context.Background()).Where("run_id = ? AND node_id = ? AND iteration = ?", runID, nodeID, iteration)
	if strings.TrimSpace(string(kind)) != "" {
		q = q.Where("kind = ?", normalizeShareKind(kind))
	}
	err := q.Order("created_at desc, id desc").First(&link).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &link, nil
}

func (s *Service) currentPendingGate(runID, nodeID string) (sharefacts.Gate, sharefacts.Run, error) {
	ctx := s.runContext()
	run, err := s.runs.Run(ctx, runID)
	if err != nil {
		return sharefacts.Gate{}, sharefacts.Run{}, ErrGateNotPending
	}
	if run.Status.IsTerminal() {
		return sharefacts.Gate{}, run, ErrRunEnded
	}
	gate, err := s.gates.LatestGate(ctx, runID, nodeID)
	if err != nil {
		return sharefacts.Gate{}, run, ErrGateNotPending
	}
	if gate.Resolved {
		return gate, run, ErrGateNotPending
	}
	node := run.Graph.FindNode(nodeID)
	if node == nil || node.Type != models.NodeTypeHumanGate {
		return gate, run, ErrNotHumanGate
	}
	return gate, run, nil
}

// Status returns leak-free status for a human_gate instance.
func (s *Service) Status(runID, nodeID string) (InboxShareStatus, error) {
	st := InboxShareStatus{State: models.ShareLinkStateNone}
	gate, run, err := s.currentPendingGate(runID, nodeID)
	if err == ErrNotHumanGate {
		return st, err
	}
	if err != nil && gate.ID == 0 {
		ctx := s.runContext()
		g, e := s.gates.LatestGate(ctx, runID, nodeID)
		if e != nil {
			return st, ErrGateNotPending
		}
		gate = g
		run, _ = s.runs.RefreshRun(ctx, runID, run)
	}
	link, lerr := s.latestLink(runID, nodeID, gate.Iteration, models.ShareLinkKindHumanGate)
	if lerr != nil {
		return st, lerr
	}
	st = s.statusFrom(link, gate, run, time.Now())
	if err == ErrNotHumanGate {
		return st, err
	}
	return st, nil
}

func (s *Service) statusFrom(link *sharestore.GateShareLink, gate sharefacts.Gate, run sharefacts.Run, now time.Time) InboxShareStatus {
	st := InboxShareStatus{
		State:   linkState(link, now),
		HasPass: ResolvePassAction(gate.Actions) != "",
		HasFail: ResolveFailAction(gate.Actions) != "",
	}
	if link != nil {
		st.TTLTier = link.TTLTier
		exp := link.ExpiresAt
		st.ExpiresAt = &exp
		st.UsedAt = link.UsedAt
		st.RevokedAt = link.RevokedAt
		if st.State == models.ShareLinkStateActive {
			st.PermissionPreset = link.PermissionPreset
			rem := int64(time.Until(link.ExpiresAt).Seconds())
			if rem < 0 {
				rem = 0
			}
			st.RemainingSec = &rem
		}
	}
	pending := !gate.Resolved && !run.Status.IsTerminal()
	hasStd := HasStandardAction(gate.Actions)
	switch st.State {
	case models.ShareLinkStateNone, models.ShareLinkStateRevoked, models.ShareLinkStateExpired:
		st.CanCreate = pending && hasStd
		st.CanManage = false
	case models.ShareLinkStateActive:
		st.CanCreate = false
		st.CanManage = pending
	case models.ShareLinkStateUsed:
		st.CanCreate = false
		st.CanManage = false
	case models.ShareLinkStateUnset:
	}
	return st
}

// Create mints a new active link (revoking any prior active for the instance).
func (s *Service) Create(runID, nodeID, ttlTier, permissionPreset, createdBy, publicOrigin string) (*CreateResult, error) {
	gate, run, err := s.currentPendingGate(runID, nodeID)
	if err != nil {
		if gate.ID != 0 && gate.Resolved {
			return nil, ErrUsedReadonly
		}
		return nil, err
	}
	if !HasStandardAction(gate.Actions) {
		return nil, ErrNoStandardAction
	}
	tier, dur, ok := ParseTTLTier(ttlTier)
	if !ok {
		return nil, ErrInvalidTTL
	}
	preset, ok := ParsePermissionPreset(permissionPreset)
	if !ok {
		return nil, ErrInvalidPermissionPreset
	}
	latest, err := s.latestLink(runID, nodeID, gate.Iteration, models.ShareLinkKindHumanGate)
	if err != nil {
		return nil, err
	}
	if latest != nil && latest.UsedAt != nil {
		return nil, ErrUsedReadonly
	}
	token, err := GenerateToken()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	link := sharestore.GateShareLink{
		ID:               newShareID(),
		TokenHash:        HashToken(token),
		Kind:             models.ShareLinkKindHumanGate,
		RunID:            runID,
		NodeID:           nodeID,
		Iteration:        gate.Iteration,
		GateID:           gateIDPtr(gate.ID),
		CreatedBy:        strings.TrimSpace(createdBy),
		TTLTier:          tier,
		PermissionPreset: preset,
		ExpiresAt:        now.Add(dur),
		CreatedAt:        now,
	}
	if err := s.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		if err := revokeActiveInTx(tx, runID, nodeID, gate.Iteration, now, models.ShareLinkKindHumanGate); err != nil {
			return err
		}
		return tx.Create(&link).Error
	}); err != nil {
		return nil, err
	}
	s.recordShareAudit(run.ID, gate.NodeID, gate.Iteration, models.AuditActionGateShareCreate, createdBy, map[string]any{
		"ttlTier":          tier,
		"permissionPreset": preset,
		"expiresAt":        link.ExpiresAt,
		"createdAt":        link.CreatedAt,
		"linkId":           link.ID,
	})
	return &CreateResult{
		ID:               link.ID,
		URL:              ShareURL(publicOrigin, token),
		TTLTier:          tier,
		PermissionPreset: preset,
		ExpiresAt:        link.ExpiresAt,
		State:            models.ShareLinkStateActive,
	}, nil
}

// Regenerate immediately revokes the active link and mints a new one with the same TTL tier.
func (s *Service) Regenerate(runID, nodeID, createdBy, publicOrigin string) (*CreateResult, error) {
	gate, run, err := s.currentPendingGate(runID, nodeID)
	if err != nil {
		return nil, err
	}
	latest, err := s.latestLink(runID, nodeID, gate.Iteration, models.ShareLinkKindHumanGate)
	if err != nil {
		return nil, err
	}
	if latest == nil || linkState(latest, time.Now()) != models.ShareLinkStateActive {
		return nil, ErrNotActive
	}
	tier := latest.TTLTier
	preset := latest.PermissionPreset
	token, err := GenerateToken()
	if err != nil {
		return nil, err
	}
	_, dur, ok := ParseTTLTier(tier)
	if !ok {
		return nil, ErrInvalidTTL
	}
	now := time.Now()
	link := sharestore.GateShareLink{
		ID:               newShareID(),
		TokenHash:        HashToken(token),
		Kind:             models.ShareLinkKindHumanGate,
		RunID:            runID,
		NodeID:           nodeID,
		Iteration:        gate.Iteration,
		GateID:           gateIDPtr(gate.ID),
		CreatedBy:        strings.TrimSpace(createdBy),
		TTLTier:          tier,
		PermissionPreset: preset,
		ExpiresAt:        now.Add(dur),
		CreatedAt:        now,
	}
	if err := s.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		if err := revokeActiveInTx(tx, runID, nodeID, gate.Iteration, now, models.ShareLinkKindHumanGate); err != nil {
			return err
		}
		return tx.Create(&link).Error
	}); err != nil {
		return nil, err
	}
	s.notifyInvalidated([]string{latest.TokenHash})
	s.recordShareAudit(run.ID, gate.NodeID, gate.Iteration, models.AuditActionGateShareRegen, createdBy, map[string]any{
		"ttlTier":          tier,
		"permissionPreset": preset,
		"expiresAt":        link.ExpiresAt,
		"createdAt":        link.CreatedAt,
		"linkId":           link.ID,
		"revokedAt":        now,
	})
	return &CreateResult{
		ID:               link.ID,
		URL:              ShareURL(publicOrigin, token),
		TTLTier:          tier,
		PermissionPreset: preset,
		ExpiresAt:        link.ExpiresAt,
		State:            models.ShareLinkStateActive,
	}, nil
}

// Revoke immediately invalidates the active link.
func (s *Service) Revoke(runID, nodeID, actor string) error {
	gate, run, err := s.currentPendingGate(runID, nodeID)
	if err != nil && err != ErrGateNotPending && err != ErrUsedReadonly && err != ErrRunEnded {
		return err
	}
	if gate.ID == 0 {
		g, e := s.gates.LatestGate(s.runContext(), runID, nodeID)
		if e != nil {
			return ErrNotFound
		}
		gate = g
	}
	latest, err := s.latestLink(runID, nodeID, gate.Iteration, models.ShareLinkKindHumanGate)
	if err != nil {
		return err
	}
	if latest == nil {
		return ErrNotFound
	}
	if linkState(latest, time.Now()) != models.ShareLinkStateActive {
		return ErrNotActive
	}
	now := time.Now()
	if err := s.db.For(context.Background()).Model(&sharestore.GateShareLink{}).Where("id = ?", latest.ID).
		Update("revoked_at", now).Error; err != nil {
		return err
	}
	s.notifyInvalidated([]string{latest.TokenHash})
	s.recordShareAudit(run.ID, gate.NodeID, gate.Iteration, models.AuditActionGateShareRevoke, actor, map[string]any{
		"revokedAt":        now,
		"expiresAt":        latest.ExpiresAt,
		"createdAt":        latest.CreatedAt,
		"linkId":           latest.ID,
		"ttlTier":          latest.TTLTier,
		"permissionPreset": latest.PermissionPreset,
	})
	return nil
}

func revokeActiveInTx(tx *gorm.DB, runID, nodeID string, iteration int, now time.Time, kind models.ShareLinkKind) error {
	q := tx.Model(&sharestore.GateShareLink{}).
		Where("run_id = ? AND node_id = ? AND iteration = ? AND used_at IS NULL AND revoked_at IS NULL AND expires_at > ?",
			runID, nodeID, iteration, now)
	if strings.TrimSpace(string(kind)) != "" {
		q = q.Where("kind = ?", normalizeShareKind(kind))
	}
	return q.Update("revoked_at", now).Error
}

// RevokeUnusedForRun invalidates unused active links for a run (cancel/finish).
func (s *Service) RevokeUnusedForRun(runID string) {
	if s == nil || s.db.For(context.Background()) == nil || strings.TrimSpace(runID) == "" {
		return
	}
	now := time.Now()
	where := "run_id = ? AND used_at IS NULL AND revoked_at IS NULL AND expires_at > ?"
	hashes := s.pluckTokenHashes(where, runID, now)
	_ = s.db.For(context.Background()).Model(&sharestore.GateShareLink{}).Where(where, runID, now).Update("revoked_at", now).Error
	s.notifyInvalidated(hashes)
}

// RevokeUnusedForGate invalidates unused active links for one gate instance.
func (s *Service) RevokeUnusedForGate(runID, nodeID string, iteration int) {
	if s == nil || s.db.For(context.Background()) == nil {
		return
	}
	now := time.Now()
	where := "run_id = ? AND node_id = ? AND iteration = ? AND used_at IS NULL AND revoked_at IS NULL AND expires_at > ?"
	hashes := s.pluckTokenHashes(where, runID, nodeID, iteration, now)
	_ = s.db.For(context.Background()).Model(&sharestore.GateShareLink{}).Where(where, runID, nodeID, iteration, now).Update("revoked_at", now).Error
	s.notifyInvalidated(hashes)
}

// RevokeUnusedForNode invalidates unused active links for a node (any iteration).
func (s *Service) RevokeUnusedForNode(runID, nodeID string) {
	if s == nil || s.db.For(context.Background()) == nil {
		return
	}
	now := time.Now()
	where := "run_id = ? AND node_id = ? AND used_at IS NULL AND revoked_at IS NULL AND expires_at > ?"
	hashes := s.pluckTokenHashes(where, runID, nodeID, now)
	_ = s.db.For(context.Background()).Model(&sharestore.GateShareLink{}).Where(where, runID, nodeID, now).Update("revoked_at", now).Error
	s.notifyInvalidated(hashes)
}

// LookupByToken hashes the token, loads by unique hash, then constant-time compares.
// A drawer bearer token resolves through SetEmbedLookup to the same link.
func (s *Service) LookupByToken(ctx context.Context, token string) (*LookupResult, models.ShareLinkState, error) {
	var hash string
	switch {
	case ValidTokenShape(token):
		hash = HashToken(token)
	case embed.IsSessionToken(token) && s.embedLookup != nil:
		ref, ok := s.embedLookup(token)
		if !ok {
			return nil, models.ShareLinkStateNone, ErrTokenInvalid
		}
		if ref.ShareTokenHash == "" {
			return s.lookupRunNodeReview(ctx, ref, HashToken(token))
		}
		hash = ref.ShareTokenHash
	default:
		return nil, models.ShareLinkStateNone, ErrTokenInvalid
	}
	var link sharestore.GateShareLink
	if err := s.db.For(ctx).Where("token_hash = ?", hash).First(&link).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, models.ShareLinkStateNone, ErrTokenInvalid
		}
		return nil, models.ShareLinkStateNone, err
	}
	if !EqualHash(link.TokenHash, hash) || link.Kind == models.ShareLinkKindAppPreview {
		return nil, models.ShareLinkStateNone, ErrTokenInvalid
	}
	st := linkState(&link, time.Now())
	kind := normalizeShareKind(link.Kind)
	run, err := s.runs.Run(ctx, link.RunID)
	if err != nil {
		return nil, st, ErrTokenInvalid
	}
	res := &LookupResult{Link: link, Kind: kind, Run: run, Node: s.runs.EffectiveNode(ctx, run, link.NodeID)}
	if kind == models.ShareLinkKindReview {
		return res, s.reviewLinkState(ctx, link, run, st), nil
	}
	if link.GateID == nil || *link.GateID == 0 {
		return nil, st, ErrTokenInvalid
	}
	gate, err := s.gates.Gate(ctx, *link.GateID)
	if err != nil {
		return nil, st, ErrTokenInvalid
	}
	res.Gate = gate
	if st == models.ShareLinkStateActive {
		if run.Status.IsTerminal() || gate.Resolved {
			st = models.ShareLinkStateUsed
		} else {
			if latest, err := s.gates.LatestGate(ctx, link.RunID, link.NodeID); err == nil {
				if latest.ID != gate.ID || latest.Iteration != link.Iteration {
					st = models.ShareLinkStateRevoked
				}
			}
		}
	}
	return res, st, nil
}

func (s *Service) reviewLinkState(ctx context.Context, link sharestore.GateShareLink, run sharefacts.Run, state models.ShareLinkState) models.ShareLinkState {
	if state != models.ShareLinkStateActive {
		return state
	}
	if run.Status.IsTerminal() {
		return models.ShareLinkStateUsed
	}
	conv, err := s.reviews.Review(ctx, link.RunID, link.NodeID, link.Iteration)
	if err != nil || conv.Done || run.Status != models.RunStatusWaitingHuman {
		return models.ShareLinkStateUsed
	}
	if latest, err := s.reviews.LatestReview(ctx, link.RunID, link.NodeID); err == nil && latest.Iteration != link.Iteration {
		return models.ShareLinkStateRevoked
	}
	return state
}

// lookupRunNodeReview backs a logged-in drawer token with a review link that
// exists only in memory: full reply permission, the latest conversation, and
// the same demotion rules as a stored review link. It has no ID, so it can
// never be consumed by decide.
func (s *Service) lookupRunNodeReview(ctx context.Context, ref EmbedRef, tokenHash string) (*LookupResult, models.ShareLinkState, error) {
	run, err := s.runs.Run(ctx, ref.RunID)
	if err != nil {
		return nil, models.ShareLinkStateNone, ErrTokenInvalid
	}
	node := s.runs.EffectiveNode(ctx, run, ref.NodeID)
	if !sharefacts.IsShareableReviewSession(node) {
		return nil, models.ShareLinkStateNone, ErrTokenInvalid
	}
	conv, err := s.reviews.LatestReview(ctx, ref.RunID, ref.NodeID)
	if err != nil {
		return nil, models.ShareLinkStateNone, ErrTokenInvalid
	}
	link := sharestore.GateShareLink{
		RunID:            ref.RunID,
		NodeID:           ref.NodeID,
		Iteration:        conv.Iteration,
		Kind:             models.ShareLinkKindReview,
		PermissionPreset: models.SharePermissionFull,
		TokenHash:        tokenHash,
		ExpiresAt:        ref.ExpiresAt,
	}
	st := models.ShareLinkStateActive
	if run.Status.IsTerminal() || conv.Done || run.Status != models.RunStatusWaitingHuman {
		st = models.ShareLinkStateUsed
	}
	return &LookupResult{Link: link, Kind: models.ShareLinkKindReview, Run: run, Node: node}, st, nil
}

// ConsumeCAS marks the link used iff still active. RowsAffected==0 → already consumed/revoked/expired.
func (s *Service) ConsumeCAS(linkID, action string) (bool, *sharestore.GateShareLink, error) {
	now := time.Now()
	db := s.db.For(context.Background())
	res := db.Model(&sharestore.GateShareLink{}).
		Where("id = ? AND used_at IS NULL AND revoked_at IS NULL AND expires_at > ?", linkID, now).
		Updates(map[string]any{"used_at": now, "used_action": action})
	if res.Error != nil {
		return false, nil, res.Error
	}
	var link sharestore.GateShareLink
	if err := db.First(&link, "id = ?", linkID).Error; err != nil {
		return false, nil, err
	}
	if res.RowsAffected == 1 {
		s.notifyInvalidated([]string{link.TokenHash})
	}
	return res.RowsAffected == 1, &link, nil
}

// RecordUsedLane notes which visitor lane's decision consumed the link.
func (s *Service) RecordUsedLane(linkID, lane string) {
	if s == nil || s.db.For(context.Background()) == nil || strings.TrimSpace(linkID) == "" || lane == "" {
		return
	}
	_ = s.db.For(context.Background()).Model(&sharestore.GateShareLink{}).
		Where("id = ? AND used_at IS NOT NULL", linkID).Update("used_lane", lane).Error
}

// RollbackConsume clears used_at/used_action so a failed resume can retry.
func (s *Service) RollbackConsume(linkID string) error {
	if s == nil || s.db.For(context.Background()) == nil || strings.TrimSpace(linkID) == "" {
		return errors.New("share service unavailable")
	}
	res := s.db.For(context.Background()).Model(&sharestore.GateShareLink{}).
		Where("id = ? AND used_at IS NOT NULL AND revoked_at IS NULL", linkID).
		Updates(map[string]any{
			"used_at":     gorm.Expr("NULL"),
			"used_action": "",
		})
	return res.Error
}

// LoadLinkByTokenHash loads a share link by its stored token hash.
func (s *Service) LoadLinkByTokenHash(tokenHash string) (*sharestore.GateShareLink, error) {
	if s == nil || s.db.For(context.Background()) == nil {
		return nil, errors.New("share service unavailable")
	}
	tokenHash = strings.TrimSpace(tokenHash)
	if tokenHash == "" {
		return nil, ErrNotFound
	}
	var link sharestore.GateShareLink
	if err := s.db.For(context.Background()).Where("token_hash = ?", tokenHash).First(&link).Error; err != nil {
		return nil, err
	}
	return &link, nil
}

// ShareURL builds /public/approvals#t=… (token only in fragment).
func ShareURL(origin, token string) string {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	if origin == "" {
		origin = ""
	}
	return origin + "/public/approvals#t=" + token
}

// PublicOriginFromRequest reconstructs scheme+host without query/path.
func PublicOriginFromRequest(scheme, host string) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	if scheme == "" {
		scheme = "https"
	}
	return strings.TrimRight(scheme, ":/") + "://" + host
}
