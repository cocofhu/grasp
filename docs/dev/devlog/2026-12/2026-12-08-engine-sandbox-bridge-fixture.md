# Engine sandbox bridge fixture synchronization

Scope includes the Engine fake provider and its in-flight confirmation test.

The test installed a new Engine provider after the dispatcher had started. The dispatcher could read the same provider while the test published the ACP client. The fake now receives the seeded client under its mutex and keeps the same Engine provider throughout the test. The confirmation and in-flight operation assertions stay in place.

Verified with 100 repeats of the in-flight echo test and the full Engine package under the Go race detector. The CI failure and matching earlier main result are tracked in #1613.
