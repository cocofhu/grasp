package kubernetes

import (
	"context"
	"fmt"

	"sandbox-gateway/internal/driver"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// PrepareStart refreshes runtime download credentials before scale=1 creates a
// new pod. Config and workspace already live on the retained /root PVC.
func (d *Driver) PrepareStart(ctx context.Context, id string, opts driver.StartOptions) error {
	if opts.RuntimeURL == "" {
		return fmt.Errorf("resume runtime URL is required")
	}
	// A Secret update cannot change EnvFrom in a live Pod. Recheck the
	// deployment and its Pods at the write boundary, including scale-down.
	state, err := d.Status(ctx, id)
	if err != nil {
		return err
	}
	if state != driver.StatusStopped {
		return fmt.Errorf("bootstrap repair requires a stopped deployment (status=%s)", state)
	}
	secrets := d.cs.CoreV1().Secrets(d.opts.Namespace)
	secret, err := secrets.Get(ctx, d.secretName(id), metav1.GetOptions{})
	if err != nil {
		return err
	}
	if secret.Data == nil {
		secret.Data = map[string][]byte{}
	}
	secret.Data["GRASP_RUNNER_GENERATION"] = []byte(opts.RunnerGeneration)
	secret.Data["GRASP_RUNTIME_URL"] = []byte(opts.RuntimeURL)
	secret.Data["SANDBOX_INJECT_HEADERS"] = []byte(opts.RuntimeHeaders)
	_, err = secrets.Update(ctx, secret, metav1.UpdateOptions{})
	return err
}
