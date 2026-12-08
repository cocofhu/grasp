# Run

`SandboxRecovery` contracts in `api` describe the frozen node, repositories
and visit used to resume a workflow sandbox. `sandboxrecovery.Reader` owns
the Run, variable and visit reads and keeps their original predicates and
order. The reader uses the original database connection, and an absent
visit leaves the provider's default route in place.

Test the Sandbox caller with
`go test ./internal/services -run '^TestWorkflowColdRecovery'`.

`VisitSelectionStore` reads an individual node visit in the original
iteration and latest-row order. The caller supplies the model choice after
validation, and the store writes the original selection fields on the same
conversation row. The `visitmodel` application owns the selection rules.
