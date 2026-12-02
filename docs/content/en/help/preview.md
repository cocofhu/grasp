---
title: App preview, annotation, and page control
navTitle: App preview and annotation
description: How an agent registers a preview, and how you pick elements to send feedback, let the agent operate the page, compare Live candidates, and share with guests.
section: use
order: 45
keywords: [preview, set_preview, pick, annotate, feedback, page control, page_click, Live, candidates, remote desktop, noVNC, share, guest]
---

![Animation: the agent registers a front-end port with set_preview, the user picks a button in the preview and sends feedback, and the preview refreshes after the fix. With "Allow Agent to control page" on, the agent toggles dark mode itself. With Live on, three candidates appear on the page and the second is adopted.](/assets/help/video/preview-en.mp4)

## The agent registers a preview {#register}

After starting a front-end server in the sandbox, the agent calls `set_preview` via grasp-tool to register the target web page. Only agents granted this tool in their capability declarations can call it; Solo, clarification, automated runs, and reviews all support previews.

- Pass either `port` (a port inside the sandbox) or `url` (an external `http(s)` address), not both. `label` sets the display name in the UI.
- Start the server in the background listening on `0.0.0.0:$PREVIEW_PORT`, the pre-mapped external port. If the project port cannot be changed, register its native port instead: the platform forwards `$PREVIEW_PORT` to it, injects the picker script, and verifies reachability.
- For an already deployed environment, register its `url` directly rather than running a reverse proxy inside the sandbox.
- Each sandbox maintains one active preview at a time; registering a new one replaces the current preview.
- Register front-end pages only. The page communicates with its own backend API and database; registering backend ports disables front-end element picking, and internal sandbox service ports are rejected.
- Once a port is registered, the browser inside the sandbox desktop navigates to that page, allowing the agent to test it in the same browser via the `chrome-devtools` MCP.
- External URLs load directly in an iframe without server-side probing; cross-origin pages cannot be annotated.

To pin a static HTML artifact instead of a live server, the agent calls `set_artifact_preview`. To compare several layouts side by side inside a question card, use the card's built-in HTML demo instead.

## Open the preview {#open}

| Where | Notes |
| --- | --- |
| Preview panel | Opens directly inside Solo or run details alongside the conversation |
| New tab | Opening via UI link or "Open in new tab" includes the chat drawer and element picker; manually entering the URL omits both, so reopen it from the UI |
| Sandbox desktop | Views the full sandbox screen over noVNC. Starts view-only; click the canvas to take control. Taking over pauses the agent's keyboard and mouse input until you click "Hand back". First launch starts the sandbox browser and takes roughly 30–60 seconds |

How previews are exposed to the browser (path proxy, dedicated subdomain, or desktop only) depends on deployment configuration; see [Gateway and previews](/en/help/gateway/#preview). For clipboard pasting in the remote desktop, see [Core concepts](/en/guide/concepts/#desktop-clipboard).

## Pick an element and send feedback {#annotate}

1. Click "Pick" in the preview. Elements highlight on hover; click one to select it.
2. Describe the issue in the feedback box and press `Ctrl/⌘ + Enter` or submit.
3. The feedback is sent to the agent along with element coordinates and an automatic screenshot, appearing directly in the conversation. Once the agent applies the fix, the preview refreshes.

Some feedback forms require selecting an element before submission. If the UI reports that the window is not ready, wait until the preview finishes loading and pick again.

## Let the agent operate the page {#page-control}

With "Allow Agent to control page" enabled in the chat drawer, the agent inspects the page via `page_state` and interacts using `page_click`, `page_input`, `page_select`, and `page_scroll` to reproduce bugs or verify flows.

- Page content read by the agent is recorded in the conversation and visible to other participants; use a test account whenever possible.
- Page commands target only the preview tab opened by the person who initiated the turn. Execution pauses when that tab leaves the foreground and transfers automatically if opened in another tab.
- If the UI reports an outdated page-control script, restart the preview.

## Live: compare three candidates before adopting {#live}

With Live enabled, send a UI request (up to 2,000 characters) and the agent generates three candidate variants for the target region directly on the preview page. Switch, adopt, or discard candidates inline:

- Sending a prompt while viewing a candidate refines that candidate or adopts the current variant.
- Sending a prompt while viewing the original discards existing candidates and generates a fresh set.
- Turning Live off preserves existing candidates.

## Share with guests {#share}

A preview can generate a share link allowing guests to open the app and chat without signing in. Links remain valid for 24 hours; generating another link of the same type replaces the previous one.

| Guest mode | Effect |
| --- | --- |
| Main session | Guests see conversation history, thinking output, and tool calls, and can send messages, stop replies, or switch models in the shared session (affecting other participants). Thinking traces may expose file paths or code snippets |
| Isolated session | Guests start in a blank conversation whose messages stay separate from the main session while still working against the same running app and workspace |

Guests may attach up to 16 files totaling 50 MiB. Before sharing a link, confirm you opened Grasp via a URL reachable by the recipient; `localhost` links work only on your machine. For temporary gate approval links, see [Accounts and security](/en/help/security/#preview-links).
