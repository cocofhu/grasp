package docker

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/testdata/drivertest"
)

func TestDriverContract(t *testing.T) {
	drivertest.RunContractTests(t, func(t *testing.T) drivertest.Fixture {
		const (
			id        = "driver-contract"
			prefix    = "contract-"
			container = prefix + id
		)
		drv := New(Options{NamePrefix: prefix})
		state := ""
		drv.run = func(_ context.Context, _ time.Duration, args ...string) (string, error) {
			switch args[0] {
			case "run":
				if !containsPair(args, "--name", container) {
					return "", fmt.Errorf("unexpected container name in %v", args)
				}
				state = "running"
				return "contract-container", nil
			case "ps":
				if state == "" {
					return "", nil
				}
				return container + "\t" + state, nil
			}
			if args[len(args)-1] != container || state == "" {
				return "", fmt.Errorf("No such container: %s", args[len(args)-1])
			}
			switch args[0] {
			case "stop":
				state = "exited"
			case "start":
				state = "running"
			case "rm":
				state = ""
			case "inspect":
				switch format := args[2]; {
				case format == "{{.State.Status}}":
					return state, nil
				case strings.HasPrefix(format, "{{range"):
					return "8765/tcp=30100\n", nil
				case strings.Contains(format, `"8765/tcp"`):
					return "30100", nil
				default:
					return "", fmt.Errorf("unexpected Docker inspect format %q", format)
				}
			default:
				return "", fmt.Errorf("unexpected Docker command %v", args)
			}
			return "", nil
		}
		return drivertest.Fixture{
			Driver: drv,
			Name:   "docker",
			Spec:   driver.Spec{ID: id, Image: "contract-image", Ports: []int{drivertest.SessionPort}},
		}
	})
}
