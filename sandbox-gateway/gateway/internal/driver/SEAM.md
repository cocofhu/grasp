# Sandbox drivers

## Capability

The gateway provisions sandboxes, controls their lifecycle, and obtains their client endpoints through `Driver`. A driver returns the gateway-assigned ID with its own resource name. A newly created or restarted sandbox can still be pending.

## Roles

| Role | Package | Responsibility |
| --- | --- | --- |
| Definition | [driver](driver.go) | Lifecycle and endpoint interface, sandbox specs, and handles |
| Providers | [docker](docker/), [kubernetes](kubernetes/), [e2b](e2b/) | Implement the interface for one backend each |
| Test provider | [fake](fake/) | Implements the interface in memory for gateway tests |
| Consumer | [service](../service/) | Uses the driver to provision and reconcile sandboxes |
| Composition | [gateway entry point](../../cmd/server/main.go) | Builds one configured driver in `buildDriver` |

The gateway config selects `docker`, `kubernetes`, or `e2b` using `driver` or `SBGW_DRIVER`. Service tests construct the fake in their fixture.

## Contract tests

Each provider's `TestDriverContract` calls [RunContractTests](testdata/drivertest/contract.go) from its test files. The suite checks missing status and inventory, create and get identity, the address for a selected port, a confirmed stop, and restart. It also checks missing status and inventory after each successful destroy, including a repeated destroy.

The fixtures run the actual drivers against local test backends. Docker uses the CLI runner test hook, Kubernetes uses a client-go fake, E2B uses its local control and relay fixture, and the fake uses its in-memory store. Provider-specific tests cover readiness, errors, snapshots, and data preservation.

```bash
go test -count=1 -json ./internal/driver/... -run '^TestDriverContract$'
```

Run the command from `sandbox-gateway/gateway` and confirm that the four provider packages each report a passing `TestDriverContract`.

## Add a provider

Implement `Driver` in its own package. Connect an existing or newly authorized configuration choice in `buildDriver`. Supply a fixture that calls the shared contract and record any provider-specific behavior in its own tests.
