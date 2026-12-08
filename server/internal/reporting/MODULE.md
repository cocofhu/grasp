# Reporting

Reporting assembles the platform dashboard and the token analytics, event and
price responses. Run and Solo own the activity counts. Workspace owns the
profile and the price setting. Workflow supplies the current workflow count and
defaults, and Tokenledger supplies usage and accounting.

The dashboard reads running workflows, queued workflows and active Solo
sessions in that order before it reads usage. Its constructor specifies
whether the caller needs token totals. The authenticated Solo task endpoint
keeps its ownership check before Reporting starts the existing read-only
transaction for usage and linked workflow runs.

The existing ledger and pricing HTTP characterization exercises the normal
routes, including null and zero usage, current prices, timezone handling and
access checks.
