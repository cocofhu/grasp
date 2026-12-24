package changes

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
)

func TestPluginEnablesWorkspaceChanges(t *testing.T) {
	if _, err := registry.Register(registry.NewHost(), "workspace-changes", Inputs{}, Register); err == nil {
		t.Fatal("missing owners accepted")
	}
	host := registry.NewConfiguredHost(func(name string, dest any) error {
		opts := dest.(*Config)
		if name != "workspace-changes" || opts.CleanupInterval != time.Minute {
			t.Fatal(name, opts)
		}
		opts.CleanupInterval = time.Hour
		return nil
	})
	input := Inputs{DB: databasetest.TemporarySQLite(t), LockSpace: func(*gorm.DB, string) error { return nil }}
	if _, err := registry.Register(registry.NewHost(), "workspace-changes", input, Register); err == nil {
		t.Fatal("missing membership reader")
	}
	input.Members = func(*gorm.DB, string) ([]changesapi.Repo, error) { return nil, nil }
	out, err := registry.Register(host, "workspace-changes", input, Register)
	if err != nil {
		t.Fatal(err)
	}
	hooks := out.Observers
	if hooks == nil || hooks.Bind == nil || hooks.Archive == nil || hooks.Retire == nil || hooks.Reader == nil {
		t.Fatal("missing workspace hooks")
	}
	if err := host.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := host.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	invalid := registry.NewConfiguredHost(func(_ string, dest any) error { dest.(*Config).CleanupInterval = 0; return nil })
	if _, err := registry.Register(invalid, "workspace-changes", input, Register); err == nil {
		t.Fatal("accepted invalid cleanup interval")
	}
}

type finalCapture struct {
	changesapi.Capture
	scopes []changesapi.Scope
}

func (f *finalCapture) Finish(_ context.Context, scope changesapi.Scope) {
	f.scopes = append(f.scopes, scope)
}

func TestArchiveScopesAndStopsOnCheckoutFailure(t *testing.T) {
	record := &finalCapture{}
	archive := archiveCheckouts(func(capture.Guest) changesapi.Capture { return record })
	var opened []string
	offline := errors.New("disconnected")
	visit := func(each func(capture.Checkout) error) error {
		for _, id := range []string{"shared", "child", "offline", "unreachable"} {
			err := each(capture.Checkout{
				SpaceID: id, Repos: []reporef.SessionRepo{{RepoDirName: id}},
				Open: func() (capture.Guest, error) {
					opened = append(opened, id)
					if id == "offline" {
						return nil, offline
					}
					return nil, nil
				},
			})
			if err != nil {
				return err
			}
		}
		return nil
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	archive(cancelled, visit)
	if len(opened) != 0 {
		t.Fatalf("cancelled archive contacted guest %v", opened)
	}
	archive(t.Context(), visit)
	if !slices.Equal(opened, []string{"shared", "child", "offline"}) || len(record.scopes) != 2 {
		t.Fatalf("checkouts %v captured %+v", opened, record.scopes)
	}
	for i, scope := range record.scopes {
		if scope.SpaceID != opened[i] || scope.Workspace != opened[i] || scope.SessionID != "" ||
			len(scope.Repos) != 1 || scope.Repos[0].RepoDirName != opened[i] {
			t.Fatalf("unexpected archive scope %+v", scope)
		}
	}
}
