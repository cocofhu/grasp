# Browser

## Context

HTTP entry points.

## Responsibilities

Connect browser desktop and preview controls to the current sandbox and deliver inspection results.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The browser registry and service own the desktop and inspection handles. HTTP handlers authorize and pass the selected preview.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Browser operations use the registered target and keep its cancellation and closure conditions.

The [media connection](media.go) uses one pool-qualified sandbox ID and launch for the screen and any later audio. Readiness probes run concurrently. Once a viewer attaches, an earlier request for the same desktop cannot replace it. The screen upgrade returns a viewer ID. Audio replies echo the requested viewer ID and request number, including on rejection. Sound controls travel on that socket, so any Server replica can accept the next viewing session. The [relay](../routes/sandbox_audio.go) opens a separate Desktop stream after checking the viewer, authorized account, running resident and launch. The browser receives tagged RFB and PCM frames. A slow audio handshake or a muted stream leaves RFB running. Ending a viewer cancels pending upgrades and closes both streams. Switching launches also discards the cached page and CDP attachment.

[Browser discovery and upgrade](cdp.go) use separate streams to the Browser service on that same launch. Chromium receives a loopback Host. Only a browser path is accepted from discovery. [Viewer controls](viewer_control.go) check the current owner, running resident, viewer lifetime and launch before using the shared page. Disconnecting an engine releases its stream without terminating Chromium.

## In-process state

The registry tracks active browser connections and cancellations.

## Tests

Run `go test ./plugins/desktop-browser/browser/...` from the repository root.
