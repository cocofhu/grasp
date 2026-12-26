package artifact_test

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/artifact"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
)

func TestProviderRequiresSessionOwner(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	sessions := conversation.NewRecords(db)
	for _, in := range []artifact.Inputs{
		{}, {DB: db},
		{DB: db, ArtifactPins: sessions, LockSession: sessions.LockSession},
		{DB: db, ArtifactPins: sessions, ArtifactSessions: sessions.ArtifactSessions},
		{DB: db, LockSession: sessions.LockSession, ArtifactSessions: sessions.ArtifactSessions},
		{ArtifactPins: sessions, LockSession: sessions.LockSession, ArtifactSessions: sessions.ArtifactSessions},
	} {
		if _, err := registry.Register(registry.NewHost(), "artifact", in, artifact.Register); err == nil {
			t.Fatal("missing attachment ownership was accepted")
		}
	}
	options := artifact.Inputs{DB: db, ArtifactPins: sessions, LockSession: sessions.LockSession, ArtifactSessions: sessions.ArtifactSessions}
	options.Project = artifacttest.Project{}
	if _, err := artifact.Register(registry.Env{}, options); err == nil {
		t.Fatal("accepted missing reply writer")
	}
	options.Replies = conversation.NewFileDeliveryReplies(db)
	options.Project = nil
	if _, err := artifact.Register(registry.Env{}, options); err == nil {
		t.Fatal("accepted missing project")
	}
	options.Project = artifacttest.Project{}
	out, err := registry.Register(registry.NewHost(), "artifact", options, artifact.Register)
	if err != nil {
		t.Fatal(err)
	}
	if out.References == nil {
		t.Fatal("reference access missing")
	}
	provider := out.Provider
	if provider == nil || provider.UploadScript == "" || provider.Reads == nil || provider.Service != out.Service || provider.Delivery != out.Delivery || out.Delivery == nil {
		t.Fatal("incomplete attachment provider")
	}
}

// A failed export still reports the originating chat, but only after authorization.
func TestWorkspaceExportFailure(t *testing.T) {
	open := artifact.BindWorkspace(func(_ context.Context, id string) (attachments.Workspace, bool) {
		return attachments.Workspace{
			SessionID: id, WorkDir: "/workspace",
			Reader: func(context.Context) (func(context.Context, string) (io.ReadCloser, error), error) {
				return func(_ context.Context, path string) (io.ReadCloser, error) {
					if path != "/workspace/report.md" && path != "/tmp/report.md" {
						t.Errorf("unexpected path %q", path)
					}
					return nil, os.ErrNotExist
				}, nil
			},
		}, id == "chat"
	})
	if _, id, err := open(t.Context(), "other", "report.md"); err == nil || id != "" {
		t.Fatal("exported without a binding")
	}
	for _, path := range []string{"report.md", "/tmp/report.md"} {
		if stream, id, err := open(t.Context(), "chat", path); !errors.Is(err, os.ErrNotExist) || stream != nil || id != "chat" {
			t.Fatalf("missing source: stream=%v chat=%q err=%v", stream, id, err)
		}
	}
}
