package artifactstore

import (
	"context"
	"net/url"
	"strconv"
	"time"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/filestore"
)

type Downloads interface {
	ReferenceDownload(conversationwire.ReferenceArtifact, string, int) *conversationwire.ReferenceArtifact
	ArtifactDownload(runID string, artifact api.Artifact) string
}

func (s Store) SignArtifactDownload(id string, revision int) string {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	file, err := s.Service.OpenFile(ctx, api.FileRef{ID: id, Revision: revision})
	if err != nil {
		return ""
	}
	defer func() { _ = file.Reader.Close() }()
	options := filestore.DownloadOptions(file.Artifact.Name, file.MimeType, false)
	options.Sandbox = true
	signed, _ := filestore.PresignReader(ctx, file.Reader, options)
	return signed
}

func (s Store) ArtifactDownload(runID string, artifact api.Artifact) string {
	if signed := s.SignArtifactDownload(artifact.ID, artifact.Revision); signed != "" {
		return signed
	}
	query := url.Values{"name": {artifact.Name}, "id": {artifact.ID}}
	if artifact.Revision > 0 {
		query.Set("revision", strconv.Itoa(artifact.Revision))
	}
	return "/mcp/runs/" + url.PathEscape(runID) + "/artifact?" + query.Encode()
}

func (s Store) ReferenceDownload(artifact conversationwire.ReferenceArtifact, id string, revision int) *conversationwire.ReferenceArtifact {
	if signed := s.SignArtifactDownload(id, revision); signed != "" {
		artifact.Download = signed
	}
	return &artifact
}
