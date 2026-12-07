package fake_test

import (
	"testing"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/driver/testdata/drivertest"
)

func TestDriverContract(t *testing.T) {
	drivertest.RunContractTests(t, func(*testing.T) drivertest.Fixture {
		return drivertest.Fixture{
			Driver: fake.New(),
			Name:   "fake",
			Spec:   driver.Spec{ID: "driver-contract", Image: "contract-image", Ports: []int{drivertest.SessionPort}},
		}
	})
}
