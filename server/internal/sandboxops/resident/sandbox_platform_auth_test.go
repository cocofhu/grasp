package resident

import (
	"testing"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/runtime"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

func TestOfficialToolCredentialRotationInvalidatesExistingSandbox(t *testing.T) {
	for _, tool := range []string{"opencode", "deepseek_harness"} {
		agent := agentapi.Agent{AcpBackend: modelrouting.Backend(tool), ModelBinding: &modelrouting.Binding{Kind: "configuration", ConfigurationID: "official"}}
		key := runtime.CredentialEnvKeyForBackend(tool)
		previous := sandboxops.ModelBindingFingerprint(agent.AcpBackend, agent.ModelBinding, map[string]string{runtime.EnvModelCredentialID: "selected", key: "previous-test-key"})
		current := sandboxops.ModelBindingFingerprint(agent.AcpBackend, agent.ModelBinding, map[string]string{runtime.EnvModelCredentialID: "selected", key: "rotated-test-key"})
		if previous == current {
			t.Fatalf("%s credential rotation did not invalidate the live sandbox", tool)
		}
		if err := checkAppliedBindings(sandboxBindings{model: current}, &sandboxrecord.Resident{ModelBindingFingerprint: previous}, nil); err == nil {
			t.Fatalf("%s reused a sandbox carrying the previous authorization", tool)
		}
	}
}
