# Sandbox operations

`cmd/server` installs `RunRegistry` in the Runtime provider. It connects the
provider's reservation, registration, retirement, recovery and log archive
capabilities to the same Sandbox service. The provider waits on the shared
capacity error exposed by `sandbox/api`.

The existing Sandbox service owns the live residents, activity counters and
their locks during this step. It also keeps the reservation transaction,
placeholder adoption and active-name update in their existing order. The
registry calls that service through the operation interface in
`run_registry.go`.

The Sandbox log endpoint calls `ReadSandboxLog` to read a running workload
or its archive. The gateway receives the original request context. Sandbox
owns the record and archive lookup on the existing database connection.

Run the registration contract with
`go test ./internal/services -run '^TestRunSandboxRegistryAdoptsReservedRow$'`.
