package filestore

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/storage/filestore/api"
)

func TestWithSharedReferencesClearsWorkspaceArchive(t *testing.T) {
	ctx := api.WithArchive(t.Context(), "archive")
	shared := WithSharedReferences(ctx)
	if archive := api.ArchiveID(shared); archive != "" {
		t.Fatalf("shared reference has workspace archive %v", archive)
	}
	if allowed := shared.Value(referenceContextKey{}); allowed != true {
		t.Fatal("shared references should allow reading existing file references")
	}
}
