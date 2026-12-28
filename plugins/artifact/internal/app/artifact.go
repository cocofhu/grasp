package app

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

// ArtifactService persists session products and their revisions.
type ArtifactService struct {
	groups       conversationapi.ArtifactPins
	db           database.Handle
	maxFileBytes int64
	lockSession  func(context.Context, string) error
	sessions     func(context.Context, string) clause.Expression
}

// NewArtifactService binds both catalog reads and namespace writes to the session owner.
func NewArtifactService(db *gorm.DB, maxBytes int64, lock func(context.Context, string) error, sessions func(context.Context, string) clause.Expression, groups conversationapi.ArtifactPins) *ArtifactService {
	if maxBytes <= 0 {
		maxBytes = MaxArtifactFileBytes
	}
	return &ArtifactService{groups: groups, db: database.NewHandle(db), maxFileBytes: maxBytes, lockSession: lock, sessions: sessions}
}

// Save persists (or replaces) an artifact within a session namespace.
func (s *ArtifactService) Save(sessionID, name, kind, content string) (string, error) {
	return s.SaveWithContext(context.Background(), sessionID, name, kind, content)
}

// SaveWithContext updates an artifact while retaining the store transaction's lifetime.
func (s *ArtifactService) SaveWithContext(ctx context.Context, sessionID, name, kind, content string) (string, error) {
	var id string
	err := s.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.lockArtifactNamespace(ctx, tx, sessionID); err != nil {
			return err
		}
		var err error
		id, err = saveArtifact(ctx, tx, sessionID, name, attachments.ArtifactKind(kind), content)
		return err
	})
	return id, err
}

func saveArtifact(ctx context.Context, db *gorm.DB, sessionID, name string, kind attachments.ArtifactKind, content string) (string, error) {
	now := time.Now()
	turnID := attachments.TurnID(ctx)
	// The file serializer stores decoded image bytes. Keep their transfer
	// length alongside the revision so metadata checks never open the object.
	size := len(content)
	if kind == attachments.ArtifactKindImage {
		decoder := base64.NewDecoder(base64.StdEncoding, strings.NewReader(strings.TrimSpace(content)))
		n, err := io.Copy(io.Discard, decoder)
		if err != nil {
			return "", err
		}
		size = int(n)
	}
	// Replace an existing same-named artifact within the session (idempotent writes).
	var existing artifactschema.Artifact
	err := db.Where("session_id = ? AND name = ?", sessionID, name).First(&existing).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}
	if err == nil {
		// Identical content within the same turn retains its revision. A
		// different turn owns a different version even if the bytes match.
		if existing.Content != content || existing.Kind != kind || existing.TurnID != turnID {
			ver := artifactschema.ArtifactVersion{
				ArtifactID: existing.ID, SessionID: existing.SessionID, Revision: existing.Revision, Kind: existing.Kind,
				SizeBytes: existing.SizeBytes, Content: existing.Content,
				MimeType: existing.MimeType, SHA256: existing.SHA256,
				CreatorChatID: existing.CreatorChatID, TurnID: existing.TurnID,
				CreatedAt: existing.UpdatedAt,
			}
			if existing.PathRef != "" {
				ver.Content = existing.PathRef
			}
			if err := db.WithContext(filestore.WithSharedReferences(ctx)).Create(&ver).Error; err != nil {
				return "", err
			}
			existing.Revision++
			existing.CreatorChatID = ""
		}
		existing.Content = content
		existing.SHA256 = ""
		existing.MimeType = ""
		existing.Kind = kind
		existing.TurnID = turnID
		existing.SizeBytes = size
		existing.UpdatedAt = now
		if err := db.Save(&existing).Error; err != nil {
			return "", err
		}
		return existing.ID, nil
	}

	a := artifactschema.Artifact{
		ID: "art-" + uuid.NewString()[:8], SessionID: sessionID, Name: name, Kind: kind,
		SizeBytes: size, Content: content, CreatedAt: now, UpdatedAt: now, Revision: 1, TurnID: turnID,
	}
	if err := db.Create(&a).Error; err != nil {
		return "", err
	}
	return a.ID, nil
}

// GetRecord reads the complete row, distinguishing an absent name from a failed lookup.
func (s *ArtifactService) GetRecord(ctx context.Context, sessionID, name string) (artifactschema.Artifact, bool, error) {
	return lookup[artifactschema.Artifact](s.db.For(ctx).WithContext(ctx).Where("session_id = ? AND name = ?", sessionID, name))
}

func lookup[T any](query *gorm.DB) (T, bool, error) {
	var row, zero T
	err := query.First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return zero, false, nil
	}
	if err != nil {
		return zero, false, err
	}
	return row, true, nil
}

// LookupContent distinguishes missing optional input from a storage failure.
func (s *ArtifactService) LookupContent(ctx context.Context, sessionID, name string) (string, bool, error) {
	row, found, err := s.GetRecord(ctx, sessionID, name)
	return row.Content, found, err
}

// List returns the session's artifact metadata (scoped to the session only).
func (s *ArtifactService) List(ctx context.Context, sessionID string) ([]attachments.Info, error) {
	var arts []artifactschema.Artifact
	if err := s.db.For(ctx).WithContext(ctx).Select("id", "revision", "name", "size_bytes").Where("session_id = ?", sessionID).Find(&arts).Error; err != nil {
		return nil, err
	}
	out := make([]attachments.Info, 0, len(arts))
	for _, a := range arts {
		out = append(out, attachments.Info{ID: a.ID, Revision: a.Revision, Name: a.Name, Size: a.SizeBytes})
	}
	return out, nil
}

// Delete removes a named artifact within a session.
func (s *ArtifactService) Delete(ctx context.Context, sessionID, name string) error {
	if sessionID == "" || name == "" {
		return nil
	}
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.lockArtifactNamespace(ctx, tx, sessionID); err != nil {
			return err
		}
		var existing artifactschema.Artifact
		err := tx.Select("id").Where("session_id = ? AND name = ?", sessionID, name).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return deleteArtifact(tx, existing.ID)
	})
}

// DeleteForSessions removes artifacts belonging to ephemeral internal checks.
// Callers must supply server-minted session IDs rather than user input.
func (s *ArtifactService) DeleteForSessions(sessionIDs ...string) error {
	if len(sessionIDs) == 0 {
		return nil
	}
	db := s.db.For(context.Background())
	if err := db.Where("session_id IN ? OR target_session_id IN ?", sessionIDs, sessionIDs).Delete(&artifactschema.ArtifactShare{}).Error; err != nil {
		return err
	}
	if err := db.Where("session_id IN ?", sessionIDs).Delete(&artifactschema.ArtifactRegistration{}).Error; err != nil {
		return err
	}
	if err := db.Where("session_id IN ?", sessionIDs).Delete(&artifactschema.ArtifactVersion{}).Error; err != nil {
		return err
	}
	return db.Delete(&artifactschema.Artifact{}, "session_id IN ?", sessionIDs).Error
}

// ArtifactFilter selects a user catalog.
type ArtifactFilter = attachments.Filter

func (s *ArtifactService) allQuery(ctx context.Context, f ArtifactFilter) *gorm.DB {
	db := s.db.For(ctx).WithContext(ctx)
	query := db.Table("artifacts").
		Select(`artifacts.id,
			artifacts.name, artifacts.kind, artifacts.size_bytes, artifacts.created_at, artifacts.updated_at, artifacts.revision,
			artifacts.mime_type, artifacts.sha256, artifacts.session_id, artifacts.private_file,
			visible_sessions.title as session_title`).
		Joins("JOIN ? AS visible_sessions ON visible_sessions.id = artifacts.session_id", s.sessions(ctx, f.UserID))
	if f.SessionID != "" {
		query = query.Where("artifacts.session_id = ?", f.SessionID)
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		pattern := "%" + strings.ToLower(sqlutil.EscapeLikePattern(q)) + "%"
		like := " LIKE ? ESCAPE ?"
		collation := ""
		if db.Name() == string(config.DatabaseDriverPostgres) {
			// Keep SQLite's ASCII-only SQL case folding with any database locale.
			collation = ` COLLATE "C"`
		}
		query = query.Where(
			"(LOWER(artifacts.name"+collation+")"+like+
				" OR LOWER(COALESCE(visible_sessions.title, '')"+collation+")"+like+")",
			pattern, `\`, pattern, `\`,
		)
	}
	return query
}

// BySession returns products for a session already authorized by the caller.
func (s *ArtifactService) BySession(ctx context.Context, id string) ([]artifactschema.Artifact, error) {
	var rows []artifactschema.Artifact
	err := s.db.For(ctx).WithContext(ctx).Where("session_id = ?", id).
		Omit("Content", "SessionTitle").Order("created_at, id").Find(&rows).Error
	return rows, err
}

// Owned authorizes a revision without reading the payload.
func (s *ArtifactService) Owned(ctx context.Context, id, userID string) (bool, error) {
	if userID == "" || id == "" {
		return false, nil
	}
	var count int64
	err := s.allQuery(ctx, ArtifactFilter{UserID: userID}).WithContext(ctx).Where("artifacts.id = ?", id).Count(&count).Error
	return count == 1, err
}

// AllPage returns a page of artifacts plus total count.
func (s *ArtifactService) AllPage(ctx context.Context, f ArtifactFilter, page, pageSize int) ([]artifactschema.Artifact, int64, error) {
	base := s.allQuery(ctx, f)
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var arts []artifactschema.Artifact
	offset := (page - 1) * pageSize
	if err := base.Order("artifacts.created_at DESC, artifacts.id").Limit(pageSize).Offset(offset).Scan(&arts).Error; err != nil {
		return nil, 0, err
	}
	return arts, total, nil
}

// AllPageBySession pages by the most recent matching artifact, then loads
// all products of each selected session, including non-matching siblings.
func (s *ArtifactService) AllPageBySession(ctx context.Context, f ArtifactFilter, page, pageSize int) ([]artifactschema.Artifact, int64, error) {
	var total int64
	if err := s.allQuery(ctx, f).Distinct("artifacts.session_id").Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if total == 0 || pageSize <= 0 {
		return []artifactschema.Artifact{}, total, nil
	}
	offset := (page - 1) * pageSize
	if offset < 0 {
		offset = 0
	}

	type sessionIDRow struct {
		SessionID string `gorm:"column:session_id"`
	}
	var rows []sessionIDRow
	if err := s.allQuery(ctx, f).
		Select("artifacts.session_id as session_id, MAX(artifacts.created_at) as latest_at").
		Group("artifacts.session_id").
		Order("latest_at DESC, artifacts.session_id").
		Limit(pageSize).
		Offset(offset).
		Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	if len(rows) == 0 {
		return []artifactschema.Artifact{}, total, nil
	}

	sessionIDs := make([]string, len(rows))
	for i, r := range rows {
		sessionIDs[i] = r.SessionID
	}

	expand := f
	expand.Q = ""
	var arts []artifactschema.Artifact
	if err := s.allQuery(ctx, expand).
		Where("artifacts.session_id IN ?", sessionIDs).
		Order("artifacts.created_at DESC, artifacts.id").
		Scan(&arts).Error; err != nil {
		return nil, 0, err
	}
	return arts, total, nil
}

// GetByID loads the current revision and its payload.
func (s *ArtifactService) GetByID(ctx context.Context, id string) (artifactschema.Artifact, bool, error) {
	return lookup[artifactschema.Artifact](s.db.For(ctx).WithContext(ctx).Where("id = ?", id))
}

// ArtifactSession returns the namespace without loading the live payload.
// Older revisions remain accessible if the live file is unavailable.
func (s *ArtifactService) ArtifactSession(ctx context.Context, id string) (string, bool, error) {
	row, found, err := lookup[artifactschema.Artifact](s.db.For(ctx).WithContext(ctx).Select("session_id").Where("id = ?", id))
	return row.SessionID, found, err
}

// DeleteByID removes an authorized artifact and its revisions atomically.
func (s *ArtifactService) DeleteByID(ctx context.Context, id string) error {
	sessionID, ok, err := s.ArtifactSession(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return attachments.ErrNotFound
	}
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.lockArtifactNamespace(ctx, tx, sessionID); err != nil {
			return err
		}
		return deleteArtifact(tx, id)
	})
}

func deleteArtifact(tx *gorm.DB, id string) error {
	if err := tx.Where("artifact_id = ?", id).Delete(&artifactschema.ArtifactShare{}).Error; err != nil {
		return err
	}
	if err := tx.Where("artifact_id = ?", id).Delete(&artifactschema.ArtifactRegistration{}).Error; err != nil {
		return err
	}
	if err := tx.Where("artifact_id = ?", id).Delete(&artifactschema.ArtifactVersion{}).Error; err != nil {
		return err
	}
	return tx.Delete(&artifactschema.Artifact{}, "id = ?", id).Error
}

// ListVersions returns archived snapshots for an artifact (no content).
func (s *ArtifactService) ListVersions(ctx context.Context, artifactID string) ([]artifactschema.ArtifactVersion, error) {
	var vers []artifactschema.ArtifactVersion
	err := s.db.For(ctx).WithContext(ctx).Where("artifact_id = ?", artifactID).Omit("Content").Order("revision").Find(&vers).Error
	return vers, err
}

// GetVersion returns one archived snapshot including content.
func (s *ArtifactService) GetVersion(ctx context.Context, artifactID string, revision int) (artifactschema.ArtifactVersion, bool, error) {
	return lookup[artifactschema.ArtifactVersion](s.db.For(ctx).WithContext(ctx).Where("artifact_id = ? AND revision = ?", artifactID, revision))
}
