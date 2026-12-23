package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

// MaxArtifactFileBytes bounds each sandbox import without buffering the file.
const MaxArtifactFileBytes int64 = 128 << 20

// Lock a persistent namespace owner before looking up a possibly absent name.
// Locking just the artifact row does not serialize two first-time MySQL imports.
func (s *ArtifactService) lockArtifactNamespace(ctx context.Context, tx *gorm.DB, id string) error {
	if s.LockSession == nil {
		return nil
	}
	return s.LockSession(database.WithTx(ctx, tx), id)
}

func artifactFileKind(name, media string) attachments.ArtifactKind {
	switch {
	case strings.HasPrefix(media, "image/"):
		return attachments.ArtifactKindImage
	case strings.HasPrefix(media, "video/"):
		return attachments.ArtifactKindVideo
	case strings.HasPrefix(media, "audio/"):
		return attachments.ArtifactKindAudio
	case media == "application/pdf":
		return attachments.ArtifactKindPDF
	case strings.HasPrefix(media, "text/") || media == "application/json":
		switch strings.ToLower(filepath.Ext(name)) {
		case ".md", ".markdown", ".json", ".yaml", ".yml", ".html", ".htm":
			return attachments.ArtifactKind(attachments.InferWriteArtifactKind(name))
		default:
			return attachments.ArtifactKindText
		}
	default:
		return attachments.ArtifactKindFile
	}
}

// SaveFile imports bytes from an already-authorized sandbox. File paths never
// come from the client when serving a download; only the owning record does.
func (s *ArtifactService) SaveFile(ctx context.Context, sessionID, name string, reader io.Reader) (artifactschema.Artifact, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "/\\\x00\r\n") || strings.Contains(name, "..") {
		return artifactschema.Artifact{}, errors.New("invalid artifact name")
	}
	if sessionID == "" {
		return artifactschema.Artifact{}, errors.New("file does not belong to this session")
	}
	db := s.db.For(ctx)
	store, err := filestore.FromDB(db)
	if err != nil {
		return artifactschema.Artifact{}, err
	}
	buffer := bufio.NewReader(reader)
	media, kind, encoding := artifactFileFormat(name, buffer)
	ref, size, err := store.PutBounded(ctx, buffer, encoding, s.maxFileBytes)
	if err != nil {
		return artifactschema.Artifact{}, err
	}
	_, digest, _ := filestore.Parse(ref)
	turnID := attachments.TurnID(ctx)
	var out artifactschema.Artifact
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.lockArtifactNamespace(ctx, tx, sessionID); err != nil {
			return err
		}
		var existing artifactschema.Artifact
		findErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("session_id = ? AND name = ?", sessionID, name).First(&existing).Error
		if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
			return findErr
		}
		now := time.Now()
		if findErr == nil {
			previousDigest := artifactDigest(existing)
			if previousDigest == digest && existing.Kind == kind && existing.TurnID == turnID {
				if err := tx.Model(&existing).UpdateColumns(map[string]any{"private_file": true}).Error; err != nil {
					return err
				}
				out = existing
				return nil
			}
			version := artifactschema.ArtifactVersion{ArtifactID: existing.ID, SessionID: sessionID, Revision: existing.Revision, Kind: existing.Kind, SizeBytes: existing.SizeBytes, Content: existing.Content, MimeType: existing.MimeType, SHA256: previousDigest, CreatedAt: existing.UpdatedAt}
			version.TurnID = existing.TurnID
			if existing.PathRef != "" {
				version.Content = existing.PathRef
			}
			if err := tx.WithContext(filestore.WithReferences(ctx)).Create(&version).Error; err != nil {
				return err
			}
			existing.Revision++
			out = existing
		} else {
			out = artifactschema.Artifact{ID: "art-" + uuid.NewString(), SessionID: sessionID, Name: name, Revision: 1, CreatedAt: now}
		}
		out.Kind, out.Content, out.PathRef = kind, ref, ref
		out.TurnID = turnID
		out.MimeType, out.SHA256, out.SizeBytes, out.UpdatedAt, out.SessionID = media, digest, int(size), now, sessionID
		out.PrivateFile = true
		return tx.WithContext(filestore.WithReferences(ctx)).Save(&out).Error
	})
	out.Content = ""
	return out, err
}

func artifactDigest(existing artifactschema.Artifact) string {
	previousDigest := existing.SHA256
	if previousDigest == "" && filestore.IsRef(existing.PathRef) {
		_, previousDigest, _ = filestore.Parse(existing.PathRef)
	}
	return previousDigest
}

func artifactFileFormat(name string, buffer *bufio.Reader) (string, attachments.ArtifactKind, string) {
	header, _ := buffer.Peek(512)
	media := strings.Split(http.DetectContentType(header), ";")[0]
	if strings.HasPrefix(media, "text/plain") {
		switch strings.ToLower(filepath.Ext(name)) {
		case ".md", ".markdown":
			media = "text/markdown"
		case ".json":
			media = "application/json"
		case ".csv":
			media = "text/csv"
		case ".yaml", ".yml":
			media = "text/yaml"
		}
	}
	kind := artifactFileKind(name, media)
	encoding := filestore.Binary
	if kind == attachments.ArtifactKindImage {
		encoding = filestore.Image
	}
	if kind == attachments.ArtifactKindMarkdown || kind == attachments.ArtifactKindText || kind == attachments.ArtifactKindJSON || kind == attachments.ArtifactKindHTML || kind == attachments.ArtifactKindYAML {
		encoding = filestore.Text
	}
	return media, kind, encoding
}

// ArtifactFile includes a seekable stream for Range/HEAD/If-Range serving.
type ArtifactFile struct {
	Artifact artifactschema.Artifact
	Reader   io.ReadSeekCloser
	MimeType string
	SHA256   string
}

// OpenFile reads the storage key without invoking the payload serializer, so a
// large media file is never materialized as a string or base64 in memory.
func (s *ArtifactService) OpenFile(ctx context.Context, id string, revision int) (ArtifactFile, error) {
	db := s.db.For(ctx)
	var row struct {
		artifactschema.Artifact
		Stored string `gorm:"column:content"`
	}
	if err := db.WithContext(ctx).Table("artifacts").Where("id = ?", id).Take(&row).Error; err != nil {
		return ArtifactFile{}, err
	}
	if revision > 0 && revision != row.Revision {
		var version struct {
			artifactschema.ArtifactVersion
			Stored string `gorm:"column:content"`
		}
		if err := db.WithContext(ctx).Table("artifact_versions").Where("artifact_id = ? AND revision = ?", id, revision).Take(&version).Error; err != nil {
			return ArtifactFile{}, err
		}
		row.Stored = version.Stored
		row.Revision, row.Kind, row.MimeType, row.SHA256, row.SizeBytes = revision, version.Kind, version.MimeType, version.SHA256, version.SizeBytes
		row.UpdatedAt = version.CreatedAt
	}
	var reader io.ReadSeekCloser
	digest := row.SHA256
	if filestore.IsRef(row.Stored) {
		store, err := filestore.FromDB(db)
		if err != nil {
			return ArtifactFile{}, err
		}
		file, err := store.Open(ctx, row.Stored)
		if err != nil {
			return ArtifactFile{}, err
		}
		reader = file
		_, digest, _ = filestore.Parse(row.Stored)
	} else {
		raw := []byte(row.Stored)
		if row.Kind == attachments.ArtifactKindImage {
			decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(row.Stored))
			if err != nil {
				return ArtifactFile{}, err
			}
			raw = decoded
		}
		reader = memoryFile{bytes.NewReader(raw)}
	}
	media := row.MimeType
	if media == "" {
		var header [512]byte
		n, err := reader.Read(header[:])
		if err != nil && err != io.EOF {
			_ = reader.Close()
			return ArtifactFile{}, err
		}
		media = strings.Split(http.DetectContentType(header[:n]), ";")[0]
		if _, err = reader.Seek(0, io.SeekStart); err != nil {
			_ = reader.Close()
			return ArtifactFile{}, err
		}
	}
	if _, _, err := mime.ParseMediaType(media); err != nil {
		media = "application/octet-stream"
	}
	return ArtifactFile{Artifact: row.Artifact, Reader: reader, MimeType: media, SHA256: digest}, nil
}

type memoryFile struct{ *bytes.Reader }

func (memoryFile) Close() error { return nil }
