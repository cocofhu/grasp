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

Run manages the catalog, visit state, failure summaries and references used by
the browser, engine and MCP. The same database connection serves listing,
activity ordering, latest-visit selection, pending Gate lookup and existing
deletion. Inbox composes the result of those reads with conversation and Share
status. Handlers use a separate VisitModels dependency for next-turn model
selection.

The store owns pinned Run references. Its schema registration keeps the
original twelfth slot. History checks Run ownership before asking Run for the
pinned reference. Variables are projected to Run's API shape when returned
over HTTP. Cross-module deletions and startup operations keep the current
transaction boundaries and order for #1474.

In the Lifecycle workflow-removal work unit, Run looks up the run IDs and
deletes its state, variables, gates, conversations and run records using the
caller’s transaction. Artifact removal runs between the variable and gate
deletes.
