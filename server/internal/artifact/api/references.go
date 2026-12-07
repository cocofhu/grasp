package api

import "context"

// ReferencePage describes one page of products in the reference picker.
type ReferencePage struct {
	Items    []Artifact
	Total    int
	NextPage int
}

// ReferenceReader finds visible artifacts and checks revisions without reading file data.
type ReferenceReader interface {
	SearchArtifactReferences(ctx context.Context, query string, page int) (ReferencePage, error)
	ArtifactReferenceRecord(ctx context.Context, id string) (Artifact, error)
	HasArtifactRevision(ctx context.Context, id string, revision int) (bool, error)
}
