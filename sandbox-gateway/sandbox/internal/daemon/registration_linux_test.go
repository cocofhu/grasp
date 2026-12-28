package daemon

import (
	"fmt"
	"net/http"
	"os"
	"syscall"
	"testing"

	"github.com/cocofhu/grasp/link"
)

// Run the production daemon in an empty root with only the pool WSS port
// reachable. The parent test owns the namespace and the private /run.
func TestIsolatedRunner(t *testing.T) {
	if os.Getenv("TEST_RUNNER_ROOT") == "" {
		t.Skip("run test-runner-registration.sh")
	}
	if err := syscall.Chroot(os.Getenv("TEST_RUNNER_ROOT")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir("/"); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Setgroups(nil); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Setgid(60001); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Setuid(60001); err != nil {
		t.Fatal(err)
	}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, k := range []string{link.RunnerCAEnv, link.RunnerKeyEnv, link.PoolEnv, link.InstanceEnv, link.GatewayEnv, link.GenerationEnv, "SBGW_API_KEYS"} {
			if os.Getenv(k) != "" {
				w.WriteHeader(403)
				return
			}
		}
		if r.Header.Get("Authorization") != "" {
			w.WriteHeader(403)
			return
		}
		_, _ = fmt.Fprint(w, "received "+r.URL.Path)
	})
	if err := Run(api, func() (bool, string) { return true, "chat" }); err != nil {
		t.Fatal(err)
	}
}
