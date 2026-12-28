// Package artifacttest provides an in-memory store and a shared storage contract.
package artifacttest

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

type artifactKey struct {
	sessionID string
	name      string
}

type revision struct {
	record attachments.Artifact
	body   string
}

type storedArtifact struct {
	live    revision
	archive []revision
}

// Fake stores live artifacts, immutable revision snapshots, and file bytes in memory.
type Fake struct {
	mu        sync.RWMutex
	byName    map[artifactKey]*storedArtifact
	byID      map[string]*storedArtifact
	fileLimit int64
	nextID    uint64
}

// NewFake opens an empty fixture. Known session IDs map to their terminal status.
func NewFake(fileLimit int64) *Fake {
	return &Fake{
		byName:    make(map[artifactKey]*storedArtifact),
		byID:      make(map[string]*storedArtifact),
		fileLimit: fileLimit,
	}
}

var _ Store = (*Fake)(nil)

func (f *Fake) getOrCreate(sessionID, name string) (*storedArtifact, bool) {
	key := artifactKey{sessionID: sessionID, name: name}
	if row := f.byName[key]; row != nil {
		return row, true
	}
	f.nextID++
	id := fmt.Sprintf("art-test-%d", f.nextID)
	row := &storedArtifact{live: revision{record: attachments.Artifact{
		ID: id, SessionID: sessionID, Name: name, Revision: 1, CreatedAt: time.Now(),
	}}}
	f.byName[key], f.byID[id] = row, row
	return row, false
}

func (a *storedArtifact) archiveLive() {
	a.archive = append(a.archive, a.live)
	a.live.record.Revision++
}

func (a *storedArtifact) write(kind, content, ref, body string, size int) {
	a.live.body = body
	a.live.record.Kind = kind
	a.live.record.Content = content
	a.live.record.PathRef = ref
	a.live.record.SizeBytes = size
	a.live.record.UpdatedAt = time.Now()
}

func fileDigest(body string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
}

func fileRef(encoding, digest string) string {
	return filestore.Prefix + encoding + "/" + digest
}

func (f *Fake) Save(_ context.Context, sessionID, name, kind, content string) (string, error) {
	body, storedContent, ref := content, content, ""
	if content != "" {
		encoding := filestore.Text
		if kind == filestore.ArtifactImageKind {
			decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(content))
			if err != nil {
				return "", fmt.Errorf("decode image payload: %w", err)
			}
			body, encoding = string(decoded), filestore.Image
			storedContent = base64.StdEncoding.EncodeToString(decoded)
		}
		ref = fileRef(encoding, fileDigest(body))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	row, exists := f.getOrCreate(sessionID, name)
	if exists && (row.live.record.Content != content || row.live.record.Kind != kind) {
		row.archiveLive()
	}
	row.write(kind, storedContent, ref, body, len(content))
	row.live.record.MimeType, row.live.record.SHA256 = "", ""
	return row.live.record.ID, nil
}

func sniffMedia(data []byte) string {
	media, _, _ := strings.Cut(http.DetectContentType(data), ";")
	return media
}

func importMedia(name string, data []byte) string {
	media := sniffMedia(data)
	if media != "text/plain" {
		return media
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown":
		return "text/markdown"
	case ".json":
		return "application/json"
	case ".csv":
		return "text/csv"
	case ".yaml", ".yml":
		return "text/yaml"
	default:
		return media
	}
}

func importKind(name, media string) attachments.ArtifactKind {
	switch {
	case strings.HasPrefix(media, "image/"):
		return attachments.ArtifactKindImage
	case strings.HasPrefix(media, "video/"):
		return attachments.ArtifactKindVideo
	case strings.HasPrefix(media, "audio/"):
		return attachments.ArtifactKindAudio
	case media == "application/pdf":
		return attachments.ArtifactKindPDF
	case strings.HasPrefix(media, "text/"), media == "application/json":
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

func (f *Fake) SaveFile(ctx context.Context, sessionID, name string, reader io.Reader) (attachments.Artifact, error) {
	if strings.TrimSpace(name) == "" || strings.ContainsAny(name, "/\\\x00\r\n") || strings.Contains(name, "..") {
		return attachments.Artifact{}, errors.New("invalid artifact name")
	}
	if sessionID == "" {
		return attachments.Artifact{}, errors.New("wrong artifact session")
	}
	if err := ctx.Err(); err != nil {
		return attachments.Artifact{}, err
	}
	if f.fileLimit < 1 {
		return attachments.Artifact{}, errors.New("invalid file size limit")
	}
	limited := reader
	if f.fileLimit < math.MaxInt64 {
		limited = io.LimitReader(reader, f.fileLimit+1)
	}
	data, err := io.ReadAll(limited)
	if err != nil {
		return attachments.Artifact{}, err
	}
	if int64(len(data)) > f.fileLimit {
		return attachments.Artifact{}, fmt.Errorf("file exceeds %d byte limit", f.fileLimit)
	}
	if err := ctx.Err(); err != nil {
		return attachments.Artifact{}, err
	}
	body := string(data)
	digest := fileDigest(body)
	media := importMedia(name, data)
	kind := importKind(name, media)
	var encoding string
	switch kind {
	case attachments.ArtifactKindImage:
		encoding = filestore.Image
	case attachments.ArtifactKindMarkdown, attachments.ArtifactKindText, attachments.ArtifactKindJSON, attachments.ArtifactKindHTML, attachments.ArtifactKindYAML:
		encoding = filestore.Text
	default:
		encoding = filestore.Binary
	}
	ref := fileRef(encoding, digest)
	content := ref
	switch encoding {
	case filestore.Text:
		content = body
	case filestore.Image:
		content = base64.StdEncoding.EncodeToString(data)
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	row, exists := f.getOrCreate(sessionID, name)
	if exists {
		_, previousDigest, _ := filestore.Parse(row.live.record.PathRef)
		if attachments.ArtifactKind(row.live.record.Kind) == kind && previousDigest == digest {
			unchanged := row.live.record
			unchanged.Content = ""
			row.live.record.PrivateFile, row.live.record.SessionID = true, sessionID
			return unchanged, nil
		}
		row.archiveLive()
	}
	row.write(string(kind), content, ref, body, len(data))
	row.live.record.MimeType, row.live.record.SHA256 = media, digest
	row.live.record.PrivateFile, row.live.record.SessionID = true, sessionID
	result := row.live.record
	result.Content = ""
	return result, nil
}

func visible(row *storedArtifact) (attachments.Artifact, bool) {
	if row == nil {
		return attachments.Artifact{}, false
	}
	return row.live.record, true
}

func (f *Fake) LookupContent(ctx context.Context, sessionID, name string) (string, bool, error) {
	row, ok, err := f.GetRecord(ctx, sessionID, name)
	return row.Content, ok, err
}

func (f *Fake) GetRecord(ctx context.Context, sessionID, name string) (attachments.Artifact, bool, error) {
	if err := ctx.Err(); err != nil {
		return attachments.Artifact{}, false, err
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	row, ok := visible(f.byName[artifactKey{sessionID: sessionID, name: name}])
	return row, ok, nil
}

func (f *Fake) GetByID(ctx context.Context, id string) (attachments.Artifact, bool, error) {
	if err := ctx.Err(); err != nil {
		return attachments.Artifact{}, false, err
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	row, ok := visible(f.byID[id])
	return row, ok, nil
}

func (f *Fake) BySession(ctx context.Context, sessionID string) ([]attachments.Artifact, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	rows := make([]attachments.Artifact, 0)
	for key, item := range f.byName {
		if key.sessionID != sessionID {
			continue
		}
		row := item.live.record
		row.Content, row.PathRef = "", ""
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(left, right attachments.Artifact) int {
		if order := left.CreatedAt.Compare(right.CreatedAt); order != 0 {
			return order
		}
		return strings.Compare(left.ID, right.ID)
	})
	return rows, nil
}

func (f *Fake) List(ctx context.Context, sessionID string) ([]attachments.Info, error) {
	rows, err := f.BySession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	result := make([]attachments.Info, 0, len(rows))
	for _, row := range rows {
		result = append(result, attachments.Info{ID: row.ID, Revision: row.Revision, Name: row.Name, Size: row.SizeBytes})
	}
	return result, nil
}

func archivedVersion(row attachments.Artifact) attachments.Version {
	return attachments.Version{
		ArtifactID: row.ID, SessionID: row.SessionID, Revision: row.Revision,
		Kind: row.Kind, SizeBytes: row.SizeBytes, Content: row.Content, PathRef: row.PathRef,
		MimeType: row.MimeType, SHA256: row.SHA256, CreatedAt: row.UpdatedAt,
	}
}

func (f *Fake) ListVersions(_ context.Context, id string) ([]attachments.Version, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	result := make([]attachments.Version, 0)
	if row := f.byID[id]; row != nil {
		for _, entry := range row.archive {
			version := archivedVersion(entry.record)
			version.Content, version.PathRef = "", ""
			result = append(result, version)
		}
	}
	return result, nil
}

func (f *Fake) GetVersion(ctx context.Context, id string, revision int) (attachments.Version, bool, error) {
	if err := ctx.Err(); err != nil {
		return attachments.Version{}, false, err
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	row := f.byID[id]
	if row == nil || revision < 1 || revision > len(row.archive) {
		return attachments.Version{}, false, nil
	}
	return archivedVersion(row.archive[revision-1].record), true, nil
}

func (f *Fake) OpenFile(ctx context.Context, ref attachments.FileRef) (attachments.File, error) {
	if err := ctx.Err(); err != nil {
		return attachments.File{}, err
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	row := f.byID[ref.ID]
	record, ok := visible(row)
	if !ok {
		return attachments.File{}, errors.New("record not found")
	}
	selected := row.live
	if ref.Revision > 0 && ref.Revision != record.Revision {
		if ref.Revision > len(row.archive) {
			return attachments.File{}, errors.New("record not found")
		}
		selected = row.archive[ref.Revision-1]
		archived := selected.record
		record.Revision, record.Kind, record.SizeBytes = archived.Revision, archived.Kind, archived.SizeBytes
		record.MimeType, record.SHA256 = archived.MimeType, archived.SHA256
		record.UpdatedAt = archived.UpdatedAt
	}
	record.Content, record.PathRef = "", ""
	media, digest := record.MimeType, record.SHA256
	if media == "" {
		media = sniffMedia([]byte(selected.body))
	}
	if selected.record.PathRef != "" {
		_, digest, _ = filestore.Parse(selected.record.PathRef)
	}
	return attachments.File{
		Artifact: record, Reader: seekableFile{strings.NewReader(selected.body)}, MimeType: media, SHA256: digest,
	}, nil
}

type seekableFile struct{ *strings.Reader }

func (seekableFile) Close() error { return nil }

func (f *Fake) Delete(_ context.Context, sessionID, name string) error {
	if sessionID == "" || name == "" {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	key := artifactKey{sessionID: sessionID, name: name}
	if row := f.byName[key]; row != nil {
		delete(f.byID, row.live.record.ID)
		delete(f.byName, key)
	}
	return nil
}

func (f *Fake) DeleteByID(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := visible(f.byID[id])
	if !ok {
		return errors.New("artifact not found")
	}
	delete(f.byName, artifactKey{sessionID: row.SessionID, name: row.Name})
	delete(f.byID, id)
	return nil
}
