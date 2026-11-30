---
title: App preview, annotation and page control
navTitle: App preview and annotation
description: How an Agent registers a preview, and how you pick elements to send feedback, let the Agent operate the page, compare Live candidates, and share with guests.
section: use
order: 45
keywords: [preview, set_preview, pick, annotate, feedback, page control, page_click, Live, candidates, remote desktop, noVNC, share, guest]
---

![Animation: the Agent registers a front-end port with set_preview, the user picks a button in the preview and sends feedback, and the preview refreshes after the fix. With "Allow Agent to control page" on, the Agent toggles dark mode itself. With Live on, three candidates appear on the page and the second is adopted.](/assets/help/video/preview-en.mp4)

## The Agent registers a preview {#register}

After starting a front-end server in the sandbox, the Agent calls `set_preview` from grasp-tool to register the page people should see. Only Agents granted this tool in their capabilities can call it; Solo, clarification, automated runs and reviews can all use it.

- Pass either `port` (a port inside the sandbox) or `url` (an external `http(s)` address), not both. `label` is the name shown in the UI.
- Start the server in the background and listen on `0.0.0.0:$PREVIEW_PORT`, the port the platform maps ahead of time. If the project port can't change, register its own port: the platform bridges `$PREVIEW_PORT` to it, injects the pick script, and checks that the port is reachable.
- For an already deployed environment, register the `url` directly instead of running a reverse proxy in the sandbox.
- Each sandbox has one active preview; registering again replaces it.
- Register only front-end pages. The page calls its own API and database; registering those ports takes picking away from the front end, and the sandbox's own service ports are rejected.
- After a port is registered, the browser on the sandbox desktop switches to that page, and the Agent can test in the same browser with the `chrome-devtools` MCP.
- External URLs open directly in an iframe and are not probed; cross-origin sites can't be annotated.

To show an HTML artifact instead of a running server, the Agent pins it with `set_artifact_preview`. To compare a few options side by side inside a question card, use the card's HTML demo instead.

## Open the preview {#open}

| Where | Notes |
| --- | --- |
| Preview panel | Open it in Solo or run details, next to the conversation |
| New tab | Opening from a link in the UI or "Open in new tab" brings the chat drawer and picking. Typing the address by hand doesn't, so reopen it from the UI |
| Sandbox desktop | The whole sandbox screen over noVNC. It starts view-only; click to take over. Taking over pauses the Agent's keyboard and mouse until you click "Hand back". The first start launches a browser in the sandbox and takes about 30–60 seconds |

How previews reach the browser (path proxy, subdomain, or desktop only) depends on deployment; see [Gateway and preview](/en/help/gateway/#preview). For pasting into the remote desktop, see [Core concepts](/en/guide/concepts/#desktop-clipboard).

## Pick an element and send feedback {#annotate}

1. Click "Pick" in the preview. Elements highlight as you hover; click one to select it.
2. Write the issue in the feedback box and press `Ctrl/⌘ + Enter` or submit.
3. The feedback goes to the Agent with the element's location and an automatic screenshot, and shows up in the conversation. The preview refreshes once the Agent fixes it.

Some feedback entries require picking an element before you can submit. If you're told the window isn't ready, wait for the preview to fill the pane and pick again.

## Let the Agent operate the page {#page-control}

With "Allow Agent to control page" on in the chat drawer, the Agent reads the page with `page_state` and clicks, types, selects and scrolls with `page_click`, `page_input`, `page_select` and `page_scroll`, to reproduce an issue or walk through a flow.

- Page content the Agent reads appears in the conversation and other participants can see it, so use a test account.
- Commands go only to the preview page opened by the person who started the turn. They pause while that page isn't in the foreground, and control moves to another tab if you open it there.
- If the page-control script is outdated, restart the preview.

## Live: compare three candidates before adopting {#live}

With Live on, send a UI request (up to 2,000 characters) and the Agent generates 3 candidates for the target area on the preview page. Switch, adopt or discard them on the page:

- Sending while a candidate exists refines it or adopts the current version.
- Sending from the original discards the candidates and generates new ones.
- Turning Live off doesn't delete existing candidates.

## Share with guests {#share}

A preview can produce a share link. Anyone with it can open the app and chat without signing in for 24 hours, and generating the same kind of link again replaces the previous one.

| Guests join | Effect |
| --- | --- |
| Main session | They see history, thinking and tool calls, and can send messages, stop replies and switch models in the same session, which affects other participants. Thinking may include file paths or code |
| Isolated session | Guests start from a blank conversation; their messages stay out of the main session while they work in the same app and workspace |

Guests can attach up to 16 files, 50 MiB in total. Before copying a link, make sure you opened Grasp from an address the other person can reach; `localhost` links work only on your machine. For temporary gate approval links, see [Accounts and security](/en/help/security/#preview-links).
