# Visit model selection

`Visits` validates a next-turn choice using the model configuration and the
Agent already resolved by the caller. The Run module owns reads and writes
through `VisitSelectionStore`. The transport adapter maps application visit
state to the existing browser and Embed model responses.

The original selection reads, validation and write remain in order. The
write records the choice for subsequent turns while the active turn uses its
existing routing. The application owns no store, lock or background worker.
