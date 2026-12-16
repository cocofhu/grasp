// Package artifacttest provides an in-memory store and a shared storage contract.
package artifacttest

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/models"
)

type artifactKey struct {
	runID string
	name  string
}

type revision struct {
	record api.Artifact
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
	runs      map[string]bool
	fileLimit int64
	nextID    uint64
}

// NewFake opens an empty fixture. Known run IDs map to their terminal status.
func NewFake(fileLimit int64, runs map[string]bool) *Fake {
	return &Fake{
		byName:    make(map[artifactKey]*storedArtifact),
		byID:      make(map[string]*storedArtifact),
		runs:      maps.Clone(runs),
		fileLimit: fileLimit,
	}
}

var _ Store = (*Fake)(nil)

func (f *Fake) getOrCreate(runID, name string) (*storedArtifact, bool) {
	key := artifactKey{runID: runID, name: name}
	if row := f.byName[key]; row != nil {
		return row, true
	}
	f.nextID++
	id := fmt.Sprintf("art-test-%d", f.nextID)
	row := &storedArtifact{live: revision{record: api.Artifact{
		ID: id, RunID: runID, Name: name, Revision: 1, CreatedAt: time.Now(),
	}}}
	f.byName[key], f.byID[id] = row, row
	return row, false
}

func (a *storedArtifact) archiveLive() {
	a.archive = append(a.archive, a.live)
	a.live.record.Revision++
}

func (a *storedArtifact) write(nodeID, kind, content, ref, body string, size int) {
	a.live.body = body
	a.live.record.NodeID = nodeID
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

func (f *Fake) Save(_ context.Context, runID, nodeID, name, kind, content string) (string, error) {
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
	row, exists := f.getOrCreate(runID, name)
	if exists && (row.live.record.Content != content || row.live.record.Kind != kind) {
		row.archiveLive()
	}
	row.write(nodeID, kind, storedContent, ref, body, len(content))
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

func importKind(name, media string) models.ArtifactKind {
	switch {
	case strings.HasPrefix(media, "image/"):
		return models.ArtifactKindImage
	case strings.HasPrefix(media, "video/"):
		return models.ArtifactKindVideo
	case strings.HasPrefix(media, "audio/"):
		return models.ArtifactKindAudio
	case media == "application/pdf":
		return models.ArtifactKindPDF
	case strings.HasPrefix(media, "text/"), media == "application/json":
		switch strings.ToLower(filepath.Ext(name)) {
		case ".md", ".markdown", ".json", ".yaml", ".yml", ".html", ".htm":
			return models.ArtifactKind(api.InferWriteArtifactKind(name))
		default:
			return models.ArtifactKindText
		}
	default:
		return models.ArtifactKindFile
	}
}

func (f *Fake) SaveFile(ctx context.Context, runID, nodeID, name, sessionID string, reader io.Reader) (api.Artifact, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "/\\\x00\r\n") || strings.Contains(name, "..") {
		return api.Artifact{}, errors.New("invalid artifact name")
	}
	if _, reserved := api.ExpectedKindForReservedName(name); reserved {
		return api.Artifact{}, errors.New("reserved contract artifacts must use their existing artifact tools")
	}
	if err := ctx.Err(); err != nil {
		return api.Artifact{}, err
	}
	if f.fileLimit < 1 {
		return api.Artifact{}, errors.New("invalid file size limit")
	}
	limited := reader
	if f.fileLimit < math.MaxInt64 {
		limited = io.LimitReader(reader, f.fileLimit+1)
	}
	data, err := io.ReadAll(limited)
	if err != nil {
		return api.Artifact{}, err
	}
	if int64(len(data)) > f.fileLimit {
		return api.Artifact{}, fmt.Errorf("file exceeds %d byte limit", f.fileLimit)
	}
	if err := ctx.Err(); err != nil {
		return api.Artifact{}, err
	}
	body := string(data)
	digest := fileDigest(body)
	media := importMedia(name, data)
	kind := importKind(name, media)
	var encoding string
	switch kind {
	case models.ArtifactKindImage:
		encoding = filestore.Image
	case models.ArtifactKindMarkdown, models.ArtifactKindText, models.ArtifactKindJSON, models.ArtifactKindHTML, models.ArtifactKindYAML:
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
	row, exists := f.getOrCreate(runID, name)
	if exists {
		_, previousDigest, _ := filestore.Parse(row.live.record.PathRef)
		if models.ArtifactKind(row.live.record.Kind) == kind && previousDigest == digest {
			unchanged := row.live.record
			unchanged.Content = ""
			row.live.record.PrivateFile, row.live.record.SessionID = true, sessionID
			return unchanged, nil
		}
		row.archiveLive()
	}
	row.write(nodeID, string(kind), content, ref, body, len(data))
	row.live.record.MimeType, row.live.record.SHA256 = media, digest
	row.live.record.PrivateFile, row.live.record.SessionID = true, sessionID
	result := row.live.record
	result.Content = ""
	return result, nil
}

func visible(row *storedArtifact) (api.Artifact, bool) {
	if row == nil || api.IsFeedbackArtifactName(row.live.record.Name) {
		return api.Artifact{}, false
	}
	return row.live.record, true
}

func (f *Fake) LookupContent(ctx context.Context, runID, name string) (string, bool, error) {
	content, found := f.Get(ctx, runID, name)
	return content, found, nil
}

func (f *Fake) GetRecord(_ context.Context, runID, name string) (api.Artifact, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return visible(f.byName[artifactKey{runID: runID, name: name}])
}

func (f *Fake) Get(ctx context.Context, runID, name string) (string, bool) {
	row, ok := f.GetRecord(ctx, runID, name)
	return row.Content, ok
}

func (f *Fake) GetByID(_ context.Context, id string) (api.Artifact, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return visible(f.byID[id])
}

func (f *Fake) ByRun(_ context.Context, runID string) []api.Artifact {
	f.mu.RLock()
	defer f.mu.RUnlock()
	rows := make([]api.Artifact, 0)
	for key, item := range f.byName {
		if key.runID != runID || key.name == api.FeedbackIndexArtifactName ||
			strings.HasPrefix(strings.ToLower(key.name), api.FeedbackArtifactPrefix) {
			continue
		}
		row := item.live.record
		row.Content, row.PathRef = "", ""
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(left, right api.Artifact) int {
		if order := left.CreatedAt.Compare(right.CreatedAt); order != 0 {
			return order
		}
		return strings.Compare(left.ID, right.ID)
	})
	return rows
}

func (f *Fake) List(ctx context.Context, runID string) []api.Info {
	rows := f.ByRun(ctx, runID)
	result := make([]api.Info, 0, len(rows))
	for _, row := range rows {
		result = append(result, api.Info{Name: row.Name, Node: row.NodeID, Size: row.SizeBytes})
	}
	return result
}

func archivedVersion(row api.Artifact) api.Version {
	return api.Version{
		ArtifactID: row.ID, RunID: row.RunID, NodeID: row.NodeID, Revision: row.Revision,
		Kind: row.Kind, SizeBytes: row.SizeBytes, Content: row.Content, PathRef: row.PathRef,
		MimeType: row.MimeType, SHA256: row.SHA256, CreatedAt: row.UpdatedAt,
	}
}

func (f *Fake) ListVersions(_ context.Context, id string) []api.Version {
	f.mu.RLock()
	defer f.mu.RUnlock()
	result := make([]api.Version, 0)
	if row := f.byID[id]; row != nil {
		for _, entry := range row.archive {
			version := archivedVersion(entry.record)
			version.Content, version.PathRef = "", ""
			result = append(result, version)
		}
	}
	return result
}

func (f *Fake) GetVersion(_ context.Context, id string, revision int) (api.Version, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	row := f.byID[id]
	if row == nil || revision < 1 || revision > len(row.archive) {
		return api.Version{}, false
	}
	return archivedVersion(row.archive[revision-1].record), true
}

func (f *Fake) OpenFile(ctx context.Context, ref api.FileRef) (api.File, error) {
	if err := ctx.Err(); err != nil {
		return api.File{}, err
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	row := f.byID[ref.ID]
	record, ok := visible(row)
	if !ok {
		return api.File{}, errors.New("record not found")
	}
	selected := row.live
	if ref.Revision > 0 && ref.Revision != record.Revision {
		if ref.Revision > len(row.archive) {
			return api.File{}, errors.New("record not found")
		}
		selected = row.archive[ref.Revision-1]
		archived := selected.record
		record.Revision, record.Kind, record.SizeBytes = archived.Revision, archived.Kind, archived.SizeBytes
		record.MimeType, record.SHA256, record.NodeID = archived.MimeType, archived.SHA256, archived.NodeID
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
	return api.File{
		Artifact: record, Reader: seekableFile{strings.NewReader(selected.body)}, MimeType: media, SHA256: digest,
	}, nil
}

type seekableFile struct{ *strings.Reader }

func (seekableFile) Close() error { return nil }

func (f *Fake) Delete(_ context.Context, runID, name string) error {
	if runID == "" || name == "" {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	key := artifactKey{runID: runID, name: name}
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
	if terminal, known := f.runs[row.RunID]; known && !terminal {
		return errors.New("cannot delete artifact: owning run has not ended")
	}
	delete(f.byName, artifactKey{runID: row.RunID, name: row.Name})
	delete(f.byID, id)
	return nil
}
