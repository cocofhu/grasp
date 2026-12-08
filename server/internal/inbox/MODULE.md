# Inbox

Inbox assembles pending approvals and clarification cards from the Run module's
read projections. It owns list ordering, pagination, and the selection and
formatting of node context. The HTTP layer supplies the live reply state, and
`sharestatus` attaches the existing share summaries after pagination.

`New` takes separate Run read ports for lists and context. Run owns the rows and queries for
gates, visits, and conversations. Inbox owns no tables, writes, or persistent
state. Use `Reader` from an HTTP handler and `sharestatus.Attach` to decorate
visible items.

The HTTP characterization in `handlers/inbox_stage4_http_contract_test.go`
covers both inbox endpoints, including empty pages, stale visits, pending
approvals, and the live clarification snapshot.
