---
title: App previews and annotations
navTitle: App preview and annotation
description: Register a preview for one chat, open an app and point to an element when sending feedback.
section: use
order: 45
keywords: [preview, set_preview, annotate, feedback, desktop, noVNC]
---

Two chats in one project can preview different apps. Use a different listening port for each service. A shared desktop still shows the same sandbox screen.

## The agent registers a preview {#register}

After starting an app, an agent with `set_preview` permission can register it through [grasp-tool](/en/help/grasp-tool/#preview).

- Pass either `port` (a port inside the sandbox) or `url` (an external `http(s)` address), not both. `label` sets the display name in the UI.
- Bind the app to `0.0.0.0` on an available port. Register its actual port and wait for the reachability check.
- For an already deployed environment, register its `url` directly rather than running a reverse proxy inside the sandbox.
- A new registration replaces this chat's active preview only. Other chats retain their selections.
- Register front-end pages only. The page communicates with its own backend API and database; registering backend ports disables front-end element picking, and internal sandbox service ports are rejected.
- Private chat registrations can open a page on the sandbox desktop. Shared chats use separate preview frames so registering an app leaves the shared desktop in place.
- External URLs load directly in an iframe without server-side probing; cross-origin pages cannot be annotated.

The agent can pin a static HTML file from this chat with `pin_artifact(artifact_id, revision?)`. Supplying a revision keeps that version on display after edits. The app preview stays available. To compare several layouts side by side inside a question card, use the card's built-in HTML demo instead.

## Find previews in a project {#project-previews}

Open **Previews** and filter by workspace. Select a card to open the app or its chat title to return to the conversation. Project admins and developers with execution access can see shared chat previews. Existing private chat previews remain in their owners’ catalogs.

Project owners can manage **Automatic screenshots** in **Project → Settings**. Turning this off deletes the project's existing preview screenshots.

Cards show the last recorded app check and screenshot time. Reading the list or loading an image leaves a sleeping sandbox asleep. With automatic screenshots enabled, **Retake screenshot** captures a new image in a separate browser. **Retry** downloads a failed image again.

Shared previews require sign-in and HTTPS or a loopback address. Browsers that block third-party cookies may prevent some resources from loading. If new resources stop loading after five minutes, reopen the preview.

## Open the preview {#open}

| Where | Notes |
| --- | --- |
| Preview panel | Open next to the current chat. |
| New tab | Opening via UI link or "Open in new tab" includes the chat drawer and element picker; manually entering the URL omits both, so reopen it from the UI |
| Sandbox desktop | Views the full sandbox screen over noVNC. Starts view-only; click the canvas to take control. Taking over pauses the agent's keyboard and mouse input until you click "Hand back". First launch starts the sandbox browser and takes roughly 30–60 seconds |

Deployment settings determine whether the browser uses a path proxy, a dedicated subdomain or the desktop. See [Gateway and preview](/en/help/gateway/#preview).

### Desktop sound and reconnecting {#desktop-sound}

Chats in a project share one desktop and browser, including cookies and sign-ins. Agents can work in separate tabs in the background. New tabs open in the background by default. Only the agent that opened a tab can operate it until the tab or connection closes. When an agent changes an existing tab or brings it to the front, the tab stays reserved until the task ends or the tab is idle for five minutes. Avoid signing in to personal accounts in shared projects.

The first agent to use the keyboard, mouse, window focus, app launcher or foreground tab gets exclusive control automatically. Other agents can still take desktop screenshots, list windows and read their own background tabs. Clicks, keystrokes, navigation and scripts can open a new window, so other agents receive an immediate busy response for those actions. Control ends when the task finishes, is cancelled or goes five minutes without foreground input. An operation already in progress can finish.

Taking control pauses new built-in desktop, browser and Blender actions. When the last viewer hands back control or times out, the original chat gets a fresh five minutes if its task is still running. The agent must take a fresh desktop screenshot before using the mouse or keyboard, and inspect each target tab before interacting with it. If the original task has ended, the next agent can take control.

The built-in Blender tool handles one call at a time. Other agents can retry when that call finishes. Releasing control leaves applications and browser sign-ins intact.

You can watch with sound off. Once the screen connects, click the speaker in the toolbar to listen. Muting leaves the screen connected. Closing the viewer or losing the screen stops sound as well.

If you took control, leaving the page or losing the screen releases your keyboard and mouse. When the browser restores a cached page, the desktop reconnects muted and in watch-only mode. Switching tabs also releases control but keeps the screen and sound connected.

If the screen disconnects during a Gateway handoff, click **Reconnect**, check the desktop, then enable sound again. Requests from an old tab cannot wake a sandbox you stopped manually. Start the sandbox from the sandbox manager before opening the desktop again.

## Pick an element and send a message {#annotate}

1. Choose **Open in new tab** in the preview panel. When the page loads, click **+** beside the message box in the chat drawer and select **Pick an element**.
2. Hover to highlight an element, then click it. The chat drawer reopens with a chip for the element beside your message.
3. Describe the change and send your message. The agent receives the message and the element details. Attach a screenshot if you want to show how the page looks.

If the picker is unavailable, describe the problem in chat. If you opened the URL manually, reopen it from the preview panel to use the chat drawer.
