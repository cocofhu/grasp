# Sandbox

Sandbox owns the records for guest identity, admission, recovery and archived
output. The sandbox and sandbox log tables stay at migration positions 13 and
14. The record store preserves run-node selection, the original status
predicates, and attribution of output captured before provider teardown.

Desktop and proxy handlers consume the persisted connection projection. The
run log export uses captures ordered by node and capture time. The list and
detail responses add the existing live gateway observation after reading the
stored record.

The current lifecycle keeps the process-local capacity mutex, per-resident
locks and live connection map. Admission still takes the settings row lock
and reserves a slot in the same transaction. Recovery still saves the point
before releasing compute, and cleanup retains its intent until external
operations finish. The cross-table work is tracked in #1474.
