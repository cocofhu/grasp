package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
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
	return s.lockSession(database.WithTx(ctx, tx), id)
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
	file, err := s.prepare(ctx, sessionID, name, reader)
	if err != nil {
		return artifactschema.Artifact{}, err
	}
	err = s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.lockArtifactNamespace(ctx, tx, sessionID); err != nil {
			return err
		}
		return file.publish(ctx, tx)
	})
	file.Content = ""
	return file.Artifact, err
}

type stagedFile struct{ artifactschema.Artifact }

func (s *ArtifactService) prepare(ctx context.Context, sessionID, name string, reader io.Reader) (stagedFile, error) {
	if strings.TrimSpace(name) == "" || name == "." || strings.ContainsAny(name, "/\\\x00\r\n") || strings.Contains(name, "..") {
		return stagedFile{}, errors.New("invalid artifact name")
	}
	if sessionID == "" {
		return stagedFile{}, errors.New("file does not belong to this session")
	}
	store, err := filestore.FromDB(s.db.For(ctx))
	if err != nil {
		return stagedFile{}, err
	}
	buffer := bufio.NewReader(reader)
	media, kind, encoding := artifactFileFormat(name, buffer)
	ref, size, err := store.PutBounded(ctx, buffer, encoding, s.maxFileBytes)
	if err != nil {
		return stagedFile{}, err
	}
	_, digest, err := filestore.Parse(ref)
	if err != nil {
		return stagedFile{}, err
	}
	return stagedFile{artifactschema.Artifact{SessionID: sessionID, TurnID: attachments.TurnID(ctx), Name: name, Kind: kind, SizeBytes: int(size), MimeType: media, SHA256: digest, Content: ref, PathRef: ref, PrivateFile: true}}, nil
}

// Read the raw reference, including for text and images. Scanning a payload
// serializer here would load the entire previous version during replacement.
func (file *stagedFile) publish(ctx context.Context, tx *gorm.DB) error {
	var row struct {
		artifactschema.Artifact
		Stored string `gorm:"column:content"`
	}
	err := tx.Table("artifacts").Clauses(clause.Locking{Strength: "UPDATE"}).Where("session_id = ? AND name = ?", file.SessionID, file.Name).Order("artifacts.id").Take(&row).Error
	now := time.Now()
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		file.ID, file.Revision, file.CreatedAt = "art-"+uuid.NewString(), 1, now
	case err != nil:
		return err
	default:
		existing := row.Artifact
		existing.PathRef = row.Stored
		digest := artifactDigest(existing)
		file.ID, file.CreatedAt, file.Revision = existing.ID, existing.CreatedAt, existing.Revision
		if digest == file.SHA256 && existing.Kind == file.Kind && existing.TurnID == file.TurnID {
			file.UpdatedAt = existing.UpdatedAt
			return tx.Model(&existing).UpdateColumns(map[string]any{"private_file": true}).Error
		}
		version := artifactschema.ArtifactVersion{ArtifactID: existing.ID, SessionID: existing.SessionID, Revision: existing.Revision, Kind: existing.Kind, SizeBytes: existing.SizeBytes, Content: row.Stored, MimeType: existing.MimeType, SHA256: digest, TurnID: existing.TurnID, CreatedAt: existing.UpdatedAt}
		if err := tx.WithContext(filestore.WithReferences(ctx)).Create(&version).Error; err != nil {
			return err
		}
		file.Revision++
	}
	file.UpdatedAt = now
	return tx.WithContext(filestore.WithReferences(ctx)).Save(&file.Artifact).Error
}

func (s *ArtifactDeliveryService) MaxFileBytes() int64 { return s.Arts.maxFileBytes }

// Register checks the live Chat before consuming bytes, then checks its
// original grant again under the namespace lock. Never hold SQL locks during
// the incoming transfer.
func (s *ArtifactDeliveryService) Register(ctx context.Context, sessionID string, in attachments.Registration) (attachments.ArtifactAttachment, error) {
	var empty attachments.ArtifactAttachment
	if in.Body == nil || in.Size < 0 || in.Size > s.MaxFileBytes() || len(in.SHA256) != 64 || strings.TrimSpace(in.OperationID) == "" || strings.ContainsRune(in.OperationID, 0) {
		return empty, errors.New("invalid artifact manifest")
	}
	turn, err := s.current(ctx, sessionID)
	if err != nil {
		return empty, err
	}
	ctx = attachments.WithTurn(ctx, turn.TurnID)
	file, err := s.Arts.prepare(ctx, sessionID, in.Name, in.Body)
	if err != nil {
		return empty, err
	}
	if int64(file.SizeBytes) != in.Size || file.SHA256 != in.SHA256 {
		return empty, errors.New("artifact size or digest mismatch")
	}
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(sessionID+"\x00"+turn.TurnID+"\x00"+in.OperationID)))
	receipt := artifactschema.ArtifactRegistration{ID: id, SessionID: sessionID, TurnID: turn.TurnID, SHA256: file.SHA256}
	err = s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.Arts.lockArtifactNamespace(ctx, tx, sessionID); err != nil {
			return err
		}
		current, err := s.current(database.WithTx(ctx, tx), sessionID)
		if err != nil || current != turn {
			return errors.New("originating turn changed")
		}
		var saved artifactschema.ArtifactRegistration
		err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&saved).Error
		if err == nil {
			if saved.SessionID != sessionID || saved.TurnID != turn.TurnID || saved.Name != file.Name || saved.SHA256 != file.SHA256 || saved.SizeBytes != file.SizeBytes {
				return errors.New("operation already registered different content")
			}
			receipt = saved
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := file.publish(ctx, tx); err != nil {
			return err
		}
		receipt.ArtifactAttachment = attachmentOf(file.Artifact)
		return tx.Create(&receipt).Error
	})
	if err != nil {
		return empty, err
	}
	return receipt.ArtifactAttachment, nil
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

type storedRevision struct {
	artifactschema.Artifact
	Stored string `gorm:"column:content"`
}

// Select the raw storage reference without invoking the payload serializer.
// An older version has its own storage key, size and digest.
func (s *ArtifactService) revision(ctx context.Context, id string, revision int) (storedRevision, error) {
	db := s.db.For(ctx)
	var row storedRevision
	if err := db.WithContext(ctx).Table("artifacts").Where("id = ?", id).Take(&row).Error; err != nil {
		return storedRevision{}, err
	}
	if revision > 0 && revision != row.Revision {
		var version struct {
			artifactschema.ArtifactVersion
			Stored string `gorm:"column:content"`
		}
		if err := db.WithContext(ctx).Table("artifact_versions").Where("artifact_id = ? AND revision = ?", id, revision).Take(&version).Error; err != nil {
			return storedRevision{}, err
		}
		row.Stored = version.Stored
		row.Revision, row.Kind, row.MimeType, row.SHA256, row.SizeBytes = revision, version.Kind, version.MimeType, version.SHA256, version.SizeBytes
		row.UpdatedAt = version.CreatedAt
	}
	return row, nil
}

// CanGetArtifact keeps authorization separate from the storage key. The
// owner grant covers the calling chat only. Attached handles are authorized
// independently by the reference provider.
func (s serviceAdapter) CanGetArtifact(ctx context.Context, sessionID string, ref attachments.FileRef) error {
	if sessionID == "" || ref.ID == "" || ref.Revision < 1 {
		return attachments.ErrNotFound
	}
	owner, found, err := s.ArtifactSession(ctx, ref.ID)
	if err != nil {
		return err
	}
	if !found || owner != sessionID {
		return attachments.ErrNotFound
	}
	return nil
}

// DescribeFile returns the exact transfer metadata without opening an object.
func (s serviceAdapter) DescribeFile(ctx context.Context, ref attachments.FileRef) (attachments.Artifact, error) {
	if ref.ID == "" || ref.Revision < 1 {
		return attachments.Artifact{}, attachments.ErrNotFound
	}
	row, err := s.store.revision(ctx, ref.ID, ref.Revision)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return attachments.Artifact{}, attachments.ErrNotFound
	}
	if err != nil {
		return attachments.Artifact{}, err
	}
	if encoding, digest, err := filestore.Parse(row.Stored); err == nil {
		if row.SHA256 != "" && row.SHA256 != digest {
			return attachments.Artifact{}, errors.New("inconsistent artifact digest")
		}
		// Save stores the encoded length of base64 images. Register and SaveFile
		// already persist the raw length and digest of the transfer.
		if row.SHA256 == "" && encoding == filestore.Image {
			file, err := s.OpenFile(ctx, ref)
			if err != nil {
				return attachments.Artifact{}, err
			}
			defer func() { _ = file.Reader.Close() }()
			size, err := file.Reader.Seek(0, io.SeekEnd)
			if err != nil {
				return attachments.Artifact{}, err
			}
			row.SizeBytes = int(size)
		}
		row.SHA256 = digest
	} else {
		raw, err := row.inlineBytes()
		if err != nil {
			return attachments.Artifact{}, err
		}
		row.SizeBytes = len(raw)
		row.SHA256 = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	return ToArtifact(row.Artifact), nil
}

func (row storedRevision) inlineBytes() ([]byte, error) {
	if row.Kind == attachments.ArtifactKindImage {
		return base64.StdEncoding.DecodeString(strings.TrimSpace(row.Stored))
	}
	return []byte(row.Stored), nil
}

// OpenFile reads the storage key without invoking the payload serializer, so a
// large media file is never materialized as a string or base64 in memory.
func (s *ArtifactService) OpenFile(ctx context.Context, id string, revision int) (ArtifactFile, error) {
	row, err := s.revision(ctx, id, revision)
	if err != nil {
		return ArtifactFile{}, err
	}
	db := s.db.For(ctx)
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
		raw, err := row.inlineBytes()
		if err != nil {
			return ArtifactFile{}, err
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
