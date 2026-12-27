package docker

import (
	"errors"
	"strings"
	"testing"

	"sandbox-gateway/internal/driver"

	"github.com/cocofhu/grasp/link"
)

func TestVerifyRunner(t *testing.T) {
	m := newMock()
	d := New(Options{})
	d.run = m.run
	spec := driver.Spec{ID: "guest", Image: "image", WorkspaceDir: "/project", Resources: driver.Resources{CPUCores: 1, MemoryMB: 128}, Env: map[string]string{
		link.RunnerKeyEnv: "allocation", link.GenerationEnv: "new-boot", link.PoolEnv: "local",
	}}
	// Docker's retained bootstrap changes the generation in the start script.
	const live = `{"Id":"abc","State":{"Status":"running"},"HostConfig":{"NanoCpus":1000000000,"Memory":134217728},"Config":{"Image":"image","Labels":{"sandbox-gateway.io/id":"guest","grasp.gateway.id":"local"},"Env":["GRASP_RUNNER_INSTANCE=guest","GRASP_RUNNER_POOL=local","WORKSPACE_DIR=/project","GRASP_RUNNER_KEY=allocation","GRASP_RUNNER_GENERATION=old-boot"]}}`
	m.on("ps", "abc", nil)
	m.on("inspect", live, nil)
	if !d.VerifyRunner(t.Context(), spec) {
		t.Fatal("same container after retained boot")
	}
	for _, change := range []string{"running", "allocation", "/project", "local", "guest", "abc", "image", "1000000000", "134217728"} {
		m.on("inspect", strings.Replace(live, change, "other", 1), nil)
		if d.VerifyRunner(t.Context(), spec) {
			t.Errorf("admitted changed %s", change)
		}
	}
	m.on("inspect", live, nil)
	for _, ids := range []string{"", "different", "abc\nlate"} {
		m.on("ps", ids, nil)
		if d.VerifyRunner(t.Context(), spec) {
			t.Error("unconfirmed single writer", ids)
		}
	}
	m.on("ps", "abc", nil)
	m.on("inspect", "", errors.New("device unavailable"))
	if d.VerifyRunner(t.Context(), spec) {
		t.Fatal("failed inspection admitted")
	}
}
