package kubernetes

import (
	"testing"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/testdata/drivertest"
)

func TestDriverContract(t *testing.T) {
	drivertest.RunContractTests(t, func(t *testing.T) drivertest.Fixture {
		return drivertest.Fixture{
			Driver: testDriver(t, false),
			Name:   "kubernetes",
			Spec:   driver.Spec{ID: "driver-contract", Image: "contract-image", Ports: []int{drivertest.SessionPort}},
		}
	})
}
