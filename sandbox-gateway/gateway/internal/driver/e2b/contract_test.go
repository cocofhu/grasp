package e2b

import (
	"testing"

	"sandbox-gateway/internal/driver/testdata/drivertest"
)

func TestDriverContract(t *testing.T) {
	drivertest.RunContractTests(t, func(t *testing.T) drivertest.Fixture {
		provider := newLifecycleProvider(t)
		return drivertest.Fixture{
			Driver: openLifecycleDriver(t, lifecycleOptions(t, provider)),
			Name:   "e2b",
			Spec:   lifecycleSpec("driver-contract"),
		}
	})
}
