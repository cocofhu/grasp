package app

import (
	"context"
	"slices"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func peers(source, target conversationapi.Session) bool {
	return source.ID != "" && target.ID != "" && source.ID != target.ID &&
		message.IsProjectChat(source.ID) == message.IsProjectChat(target.ID) &&
		source.UserID != "" && source.UserID == target.UserID && source.TenantID == target.TenantID &&
		source.ProjectID != "" && source.ProjectID == target.ProjectID &&
		!source.WorkspaceDeleted && !target.WorkspaceDeleted
}

func (s serviceAdapter) participants(ctx context.Context, ids ...string) (map[string]conversationapi.Session, error) {
	rows, err := s.pins.ArtifactParticipants(ctx, ids...)
	if err != nil {
		return nil, err
	}
	out := make(map[string]conversationapi.Session, len(rows))
	for _, row := range rows {
		out[row.ID] = row
	}
	return out, nil
}

// ShareArtifact verifies the tool before taking any SQL locks. Only the
// original live turn can change a version created by this Chat.
func (s serviceAdapter) ShareArtifact(ctx context.Context, sessionID, token, target string, ref attachments.FileRef, revoke bool) error {
	if s.permission == nil || token == "" || s.permission.RequireTool(ctx, sessionID, token, grantsapi.ToolShareArtifact) != nil {
		return attachments.ErrNotFound
	}
	turn, err := s.permission.CurrentConversationTurn(ctx, sessionID)
	if err != nil || turn.SessionID != sessionID || turn.TurnID == "" || turn.ChatID == "" {
		return attachments.ErrNotFound
	}
	return s.changeShare(ctx, sessionID, target, ref, revoke, func(ctx context.Context, source conversationapi.Session, a artifactschema.Artifact) bool {
		if !createdBy(source, turn.ChatID, a) {
			return false
		}
		current, err := s.permission.CurrentConversationTurn(ctx, sessionID)
		return err == nil && current == turn
	})
}

func createdBy(source conversationapi.Session, chat string, a artifactschema.Artifact) bool {
	return source.Status == sessionstate.Running && chat != "" && chat == source.ChatID && a.CreatorChatID == chat && a.SessionID == source.ID
}

// HandoffSharing uses the same direct, revocable grants as share_artifact.
// Admission already holds the session namespace locks in canonical order.
func (s *ArtifactService) HandoffSharing(pins conversationapi.ArtifactPins) attachments.HandoffSharing {
	return func(ctx context.Context, id, chat, target string, refs []attachments.FileRef) error {
		if !database.InTransaction(ctx) {
			return attachments.ErrNotFound
		}
		sessions, err := (serviceAdapter{store: s, pins: pins}).participants(ctx, id, target)
		if err != nil {
			return err
		}
		source := sessions[id]
		if !peers(source, sessions[target]) {
			return attachments.ErrNotFound
		}
		versions, err := s.versionBatch(ctx, refs)
		if err != nil {
			return err
		}
		for _, ref := range refs {
			a, ok := versions[ref]
			if !ok || !createdBy(source, chat, a) {
				return attachments.ErrNotFound
			}
			if err := grantVersion(s.db.For(ctx).WithContext(ctx), source, target, a); err != nil {
				return err
			}
		}
		return nil
	}
}

// A skipped insert is only a success when the exact share already exists.
func grantVersion(tx *gorm.DB, source conversationapi.Session, target string, a artifactschema.Artifact) error {
	grant := artifactschema.ArtifactShare{SessionID: source.ID, TargetSessionID: target, ArtifactID: a.ID, Revision: a.Revision, TenantID: source.TenantID}
	write := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&grant)
	if write.Error != nil || write.RowsAffected == 1 {
		return write.Error
	}
	var stored artifactschema.ArtifactShare
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(&grant).Take(&stored).Error; err != nil {
		return err
	}
	if stored != grant {
		return attachments.ErrNotFound
	}
	return nil
}

// SetShare takes the authenticated account from the page, never from the body.
func (s serviceAdapter) SetShare(ctx context.Context, user, sessionID, target string, ref attachments.FileRef, revoke bool) error {
	// A share belongs to the receiving group. Granting through any side
	// chat and revoking through its parent must refer to a single row.
	ids, err := s.store.groupIDs(ctx, target)
	if err != nil {
		return err
	}
	if slices.Contains(ids, sessionID) {
		return attachments.ErrNotFound
	}
	return s.changeShare(ctx, sessionID, ids[0], ref, revoke, func(_ context.Context, source conversationapi.Session, _ artifactschema.Artifact) bool {
		return user != "" && source.UserID == user
	})
}

type shareAuthority func(context.Context, conversationapi.Session, artifactschema.Artifact) bool

func (s serviceAdapter) changeShare(ctx context.Context, id, target string, ref attachments.FileRef, revoke bool, allowed shareAuthority) error {
	if id == "" || target == id || strings.TrimSpace(target) == "" || ref.ID == "" || ref.Revision < 1 {
		return attachments.ErrNotFound
	}
	db := s.store.db.For(ctx)
	// A mismatched tenant returns a failed handle. Do not begin a transaction
	// on it: the driver could acquire a connection before returning the error.
	if db.Error != nil {
		return db.Error
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ctx := database.WithTx(ctx, tx)
		// Opposite-direction grants must acquire both namespace locks in the same order.
		for _, key := range []string{min(id, target), max(id, target)} {
			if err := s.store.lockSession(ctx, key); err != nil {
				return err
			}
		}
		sessions, err := s.participants(ctx, id, target)
		if err != nil {
			return err
		}
		source := sessions[id]
		if !peers(source, sessions[target]) {
			return attachments.ErrNotFound
		}
		a, err := s.store.versionMetadata(ctx, ref)
		if err != nil {
			return err
		}
		if a.SessionID != id || !allowed(ctx, source, a) {
			return attachments.ErrNotFound
		}
		if revoke {
			return tx.Where("session_id = ? AND target_session_id = ? AND artifact_id = ? AND revision = ? AND tenant_id = ?", id, target, a.ID, a.Revision, source.TenantID).Delete(&artifactschema.ArtifactShare{}).Error
		}
		return grantVersion(tx, source, target, a)
	})
}

func (s serviceAdapter) ShareTargets(ctx context.Context, user, id string, ref attachments.FileRef) ([]string, error) {
	a, err := s.store.versionMetadata(ctx, ref)
	if err != nil {
		return nil, err
	}
	sessions, err := s.participants(ctx, id)
	if err != nil {
		return nil, err
	}
	source := sessions[id]
	if user == "" || source.UserID != user || a.SessionID != id {
		return nil, attachments.ErrNotFound
	}
	targets := []string{}
	err = s.store.db.For(ctx).WithContext(ctx).Model(&artifactschema.ArtifactShare{}).
		Where("session_id = ? AND artifact_id = ? AND revision = ? AND tenant_id = ?", id, a.ID, a.Revision, source.TenantID).
		Order("target_session_id").Pluck("target_session_id", &targets).Error
	if err != nil || len(targets) == 0 {
		return targets, err
	}
	recipients, err := s.participants(ctx, targets...)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(targets, func(target string) bool { return !peers(source, recipients[target]) }), nil
}
