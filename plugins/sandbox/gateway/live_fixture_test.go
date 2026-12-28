package gateway

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// Use the same private object store with either an isolated PG schema or the
// local fixture. Never use the Gateway's inventory as the Server database.
func liveBundles(t *testing.T, name string) *bundleFixture {
	t.Helper()
	if os.Getenv("TEST_POSTGRES_DSN") == "" {
		return testBundles(t, name)
	}
	cfg := config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	if err := db.Create(&sandboxschema.Sandbox{Name: name, ProjectID: name, ProjectOwner: "owner", Token: "allocation"}).Error; err != nil {
		t.Fatal(err)
	}
	return &bundleFixture{sandboxrecords.NewBundles(db, databasetest.S3Bucket(t)), db}
}

func (s *bundleFixture) bindLive(t *testing.T, project, old, id, password string) {
	t.Helper()
	result := s.db.Model(&sandboxschema.Sandbox{}).Where("project_id = ? AND project_owner = ? AND name = ?", project, "owner", old).
		Updates(map[string]any{"name": id, "token": password})
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatalf("bind live allocation: rows=%d err=%v", result.RowsAffected, result.Error)
	}
}

func (s *bundleFixture) livePassword(project string) func(string) string {
	return func(id string) string {
		var row sandboxschema.Sandbox
		if _, _, err := splitGatewayID(id); err != nil {
			return ""
		}
		read := s.db.Select("token").Where("project_id = ? AND project_owner = ? AND name = ?", project, "owner", id).Find(&row)
		if read.Error != nil || read.RowsAffected != 1 {
			return ""
		}
		return row.Token
	}
}

func TestLiveAllocationPasswordScope(t *testing.T) {
	store := liveBundles(t, "first")
	id := qualifiedGatewayID("local", "one")
	password := store.livePassword("first")
	store.bindLive(t, "first", "first", id, "old")
	if password(id) != "old" || password(qualifiedGatewayID("other", "one")) != "" || store.livePassword("second")(id) != "" {
		t.Fatal("wrong project or pool resolved the test credential")
	}
	store.bindLive(t, "first", id, id, "fresh")
	if password(id) != "fresh" {
		t.Fatal("stale test credential after cold resume")
	}
}

func workspaceMetadata(t *testing.T, ctx context.Context, sb *Sandbox) string {
	t.Helper()
	value, err := sb.Exec(ctx, time.Minute, "stat", "-c", "%a:%u:%g", sb.WorkspaceDir)
	if err != nil || strings.TrimSpace(value) == "" {
		t.Fatalf("workspace metadata: %v", err)
	}
	t.Logf("workspace mode:uid:gid %s", strings.TrimSpace(value))
	return value
}

func checkLiveIdle(t *testing.T, ctx context.Context, sb *Sandbox) {
	t.Helper()
	state, err := sb.ProbeActivity(ctx)
	if err != nil || state.Model || state.Background {
		t.Fatalf("cannot archive an active or unknown workspace: %+v err=%v", state, err)
	}
}

// The isolated K3s driver controls fault timing over stdin/stdout. It must
// acknowledge this exact allocation and launch before the next operation.
func replicaCheckpoint(t *testing.T, ctx context.Context, phase string, sb *Sandbox) {
	t.Helper()
	_, native, err := splitGatewayID(sb.ID)
	if err != nil || sb.runtimeBinding == "" {
		t.Fatal("missing live binding")
	}
	fmt.Println("K8S", phase, native, sb.runtimeBinding)
	var ack string
	if _, err := fmt.Scanln(&ack); err != nil || ack != phase || ctx.Err() != nil {
		t.Fatalf("checkpoint %s was not acknowledged", phase)
	}
}

// Only read probes can be retried after a replica leaves. A successful
// registration alone does not prove that the ordinary service path works.
func checkLiveRead(t *testing.T, ctx context.Context, sb *Sandbox, marker string) {
	t.Helper()
	probe, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for {
		row, err := sb.mgr.gw.Inspect(probe, sb.ID)
		if err == nil && row.RunnerOnline && row.RuntimeBinding == sb.runtimeBinding {
			got, err := sb.Exec(probe, time.Minute, "cat", "/root/workspace/.grasp-resume-probe")
			if err == nil {
				if strings.TrimSpace(got) != marker {
					t.Fatal("wrong workspace after takeover")
				}
				return
			}
		}
		select {
		case <-probe.Done():
			t.Fatal("takeover did not restore authenticated workspace access")
		case <-time.After(250 * time.Millisecond):
		}
	}
}
