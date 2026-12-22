package api

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/kernel/registry"
)

// ReferencePage describes one page of products in the reference picker.
type ReferencePage struct {
	Items    []Artifact
	Total    int
	NextPage int
}

// ReferenceReader finds visible artifacts and checks revisions without reading file data.
type ReferenceReader interface {
	SearchArtifactReferences(ctx context.Context, userID, query string, page int) (ReferencePage, error)
	ArtifactReferenceRecord(ctx context.Context, userID, id string) (Artifact, error)
	HasArtifactRevision(ctx context.Context, id string, revision int) (bool, error)
}

// ErrReferenceNotFound reports that a referenced artifact is missing or hidden.
var ErrReferenceNotFound = errors.New("referenced artifact not found")

// ReferenceAccess is what a reference source reads from the artifact module.
type ReferenceAccess interface {
	ReferenceReader
	Files
}

// References is the core capability slot holding the artifact module's
// reference access. The artifact plugin fills it before its dependents load.
var References = registry.NewSlot[ReferenceAccess]("artifact.references")
