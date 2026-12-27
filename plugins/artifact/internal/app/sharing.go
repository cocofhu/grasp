package app

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func peers(source, target conversationapi.Session) bool {
	return source.ID != "" && target.ID != "" && source.ID != target.ID &&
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
		if source.Status != sessionstate.Running || turn.ChatID != source.ChatID || a.CreatorChatID != turn.ChatID {
			return false
		}
		current, err := s.permission.CurrentConversationTurn(ctx, sessionID)
		return err == nil && current == turn
	})
}

// SetShare takes the authenticated account from the page, never from the body.
func (s serviceAdapter) SetShare(ctx context.Context, user, sessionID, target string, ref attachments.FileRef, revoke bool) error {
	return s.changeShare(ctx, sessionID, target, ref, revoke, func(_ context.Context, source conversationapi.Session, _ artifactschema.Artifact) bool {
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
		grant := artifactschema.ArtifactShare{SessionID: id, TargetSessionID: target, ArtifactID: a.ID, Revision: a.Revision, TenantID: source.TenantID}
		if revoke {
			return tx.Where("session_id = ? AND target_session_id = ? AND artifact_id = ? AND revision = ? AND tenant_id = ?", id, target, a.ID, a.Revision, source.TenantID).Delete(&artifactschema.ArtifactShare{}).Error
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&grant).Error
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
	return targets, err
}

// versionMetadata never deserializes file bytes. If a concurrent overwrite
// moves the chosen revision into history, the same exact key remains valid.
func (s *ArtifactService) versionMetadata(ctx context.Context, ref attachments.FileRef) (artifactschema.Artifact, error) {
	var a artifactschema.Artifact
	if ref.ID == "" || ref.Revision < 1 {
		return a, attachments.ErrNotFound
	}
	db := s.db.For(ctx).WithContext(ctx)
	err := db.Omit("Content", "SessionTitle").Where("id = ?", ref.ID).Take(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && (a.ID != ref.ID || a.Revision < ref.Revision) {
		return a, attachments.ErrNotFound
	}
	if err != nil || ref.Revision == a.Revision {
		return a, err
	}
	var v artifactschema.ArtifactVersion
	err = db.Omit("Content").Where("artifact_id = ? AND session_id = ? AND revision = ?", ref.ID, a.SessionID, ref.Revision).Take(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return a, attachments.ErrNotFound
	}
	if err != nil {
		return a, err
	}
	a.Revision, a.Kind, a.SizeBytes, a.MimeType, a.SHA256 = v.Revision, v.Kind, v.SizeBytes, v.MimeType, v.SHA256
	a.UpdatedAt, a.TurnID, a.CreatorChatID = v.CreatedAt, v.TurnID, v.CreatorChatID
	return a, nil
}
