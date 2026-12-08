# Solo flow

Solo flow runs the queue shared by a Solo session's browser, embedded drawer and public conversation entry points. The Solo record owner still checks session ownership and supplies the current session. Each entry point reaches the same `chatsession` FIFO, worker and replay stream.

Queue edits work with the existing worker, if one is present. Reorder on a cold session succeeds. Removing or steering a missing waiting item preserves the existing error. Cancellation of a shared conversation compares the turn identity in the same queue transition that cancels it.

The existing Solo registry owns the worker lifetime. `chatsession` owns FIFO order, revision, transitions and persistence. The Solo chat owns the live turn phase and Sandbox ID. Agent cancellation and steering use the current backend through the same resident and retain the original lock scope.

Queued payloads use the existing `solo` persistence scope and retain their field names and omission rules. The queue contract tests cover browser and drawer responses, shared ordering, cancellation, and the interrupted terminal event.
