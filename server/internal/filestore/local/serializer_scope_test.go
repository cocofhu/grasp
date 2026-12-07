package filestore

import (
	"context"
	"testing"
)

func TestWithSharedReferencesClearsWorkspaceArchive(t *testing.T) {
	ctx := context.WithValue(t.Context(), workspaceArchiveKey{}, "archive")
	shared := WithSharedReferences(ctx)
	if archive := shared.Value(workspaceArchiveKey{}); archive != "" {
		t.Fatalf("shared reference has workspace archive %v", archive)
	}
	if allowed := shared.Value(referenceContextKey{}); allowed != true {
		t.Fatal("shared references should allow reading existing file references")
	}
}
