package projects_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

func TestSnapshotLogBranchDrift(t *testing.T) {
	f := newFixture(t, "web", "api")
	task := f.create(api.SpaceInput{Name: "private-task"})
	src := f.path(task.ID, "api")
	f.git(src, "switch", "-c", "private-branch")
	var out bytes.Buffer
	id := uuid.NewString()
	ctx := zerolog.New(&out).With().Str("request_id", id).Logger().WithContext(t.Context())
	in := api.SpaceInput{Name: "private-copy", SourceSpaceID: task.ID, Isolated: true, RequestID: uuid.NewString()}
	copy, err := f.service.CreateSpace(ctx, "alice", f.root.ID, in)
	if err != nil || copy.Ready || len(copy.Repos) != 2 || copy.Repos[1].Error != "unsafeDirectory" {
		t.Fatalf("expected original retry state, got %+v, %v", copy, err)
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || strings.Contains(out.String(), "private-") ||
		got["event"] != "workspace.snapshot" || got["reason"] != "branch_mismatch" || got["member_index"] != float64(2) ||
		got["request_id"] != id || got["outcome"] != "failed" || got["cost_ms"] == nil || got["members"] != float64(2) {
		t.Fatalf("unexpected log: %s %v", out.String(), err)
	}
	f.git(src, "switch", task.Repos[1].Branch)
	out.Reset()
	retry, err := f.service.CreateSpace(ctx, "alice", f.root.ID, in)
	if err != nil || !retry.Ready || retry.ID != copy.ID || !strings.Contains(out.String(), `"outcome":"ready"`) || strings.Contains(out.String(), "private-") {
		t.Fatalf("retry failed: %+v %v %s", retry, err, out.String())
	}
}
