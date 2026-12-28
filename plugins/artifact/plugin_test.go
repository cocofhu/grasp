package artifact_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/artifact"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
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
	if provider == nil || provider.Reads == nil || provider.Service != out.Service || provider.Delivery != out.Delivery || out.Delivery == nil {
		t.Fatal("incomplete attachment provider")
	}
}
