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

`VerifyRunner` checks the actual allocation and workspace before registration
and service admission. A missing, ambiguous or unavailable provider resource
fails verification. Established Sessions repeat the check before new
commands. Kubernetes implements `RunnerCommandVerifier` to limit those Pod
queries to the sandbox labels. Registration and new streams still check
every active consumer of the PVC, including Pods without those labels.

For online status, the gateway checks Redis for a route matching the saved
launch before reading provider resources. Kubernetes implements
`RunnerInventory` to read the namespace UID and Pod list at most once per
list request. Each allocation still gets its own Deployment, Secret and PVC
checks. Detail and admission checks use fresh observations.

Each Kubernetes driver shares one client-go token bucket across typed API
groups and Secret metadata reads. The budget is 25 requests per second with
a burst of 50. One live Runner check alone needs five reads, so stream
admission, status and command checks can overlap without spending the
handshake window waiting for client-go's default five requests per second.
Each Gateway replica has its own budget.

`SnapshotRestorer` distinguishes a replacement VM from
native pause so Gateway can persist fresh credentials before dispatch.
E2B implements `NativeResumeRetrier` for an explicit retry after a lost
Connect response. It requires the saved Runner binding and workspace.
Status checks never call Connect or confirm a pending stop.

## Contract tests

Each provider's `TestDriverContract` calls [RunContractTests](testdata/drivertest/contract.go) from its test files. The suite checks missing status and inventory, create and get identity, the address for a selected port, a confirmed stop, and restart. It also checks missing status and inventory after each successful destroy, including a repeated destroy.

The fixtures run the actual drivers against local test backends. Docker uses the CLI runner test hook, Kubernetes uses a client-go fake, E2B uses its local control and relay fixture, and the fake uses its in-memory store. Provider-specific tests cover readiness, errors, snapshots, and data preservation.

```bash
go test -count=1 -json ./internal/driver/... -run '^TestDriverContract$'
```

Run the command from `sandbox-gateway/gateway` and confirm that the four provider packages each report a passing `TestDriverContract`.

## Add a provider

Implement `Driver` in its own package. Connect an existing or newly authorized configuration choice in `buildDriver`. Supply a fixture that calls the shared contract and record any provider-specific behavior in its own tests.
