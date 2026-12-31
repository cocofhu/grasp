package app

import (
	"fmt"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

// validateAdditionalModelConfigurations validates each alternate with its own
// coding tool; the Agent's acpBackend only describes the default group.
func validateAdditionalModelConfigurations(binding *modelrouting.AgentBinding, resolve func(*modelrouting.AgentBinding) (string, error), validate func(string, *modelrouting.AgentBinding) error) error {
	for _, id := range modelrouting.ConfigurationIDs(binding) {
		if id == binding.ConfigurationID {
			continue
		}
		if resolve == nil {
			return fmt.Errorf("model configuration resolver unavailable")
		}
		ref := modelrouting.ConfigurationReference(id)
		backend, err := resolve(ref)
		if err != nil {
			return err
		}
		if validate != nil {
			if err := validate(backend, ref); err != nil {
				return err
			}
		}
	}
	return nil
}

func withoutModelRoutingEnv(env map[string]string) map[string]string {
	out := make(map[string]string, len(env))
	for k, v := range env {
		out[k] = v
	}
	envauth.ClearModelRoutingEnv(out)
	return out
}
