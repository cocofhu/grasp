package i18n

const (
	// Agent process and connection failures.
	AgentPipeBroken     Key = "agent_pipe_broken"
	AgentStdoutClosed   Key = "agent_stdout_closed"
	WaitTimedOut        Key = "wait_timed_out"
	OperationCancelled  Key = "operation_cancelled"
	AgentProcessEnded   Key = "agent_process_ended"
	ExitCode            Key = "exit_code"
	ExitCodeSuffix      Key = "exit_code_suffix"
	CheckAgentStderr    Key = "check_agent_stderr"
	CheckAgentLogin     Key = "check_agent_login"
	AgentExitedRetry    Key = "agent_exited_retry"
	OneshotSessionEnded Key = "oneshot_session_ended"
	ReconnectAgent      Key = "reconnect_agent"
	AgentRebuildFailed  Key = "agent_rebuild_failed"
	MultiTabCancelled   Key = "multi_tab_cancelled"
	SteerMalformed      Key = "steer_malformed"
	PermissionMalformed Key = "permission_malformed"
	UnknownOperation    Key = "unknown_operation"
	SteerUnconfirmed    Key = "steer_unconfirmed"
	SteerNotDelivered   Key = "steer_not_delivered"
	SteerUnconfirmedEnd Key = "steer_unconfirmed_end"
	SteerQueuedLost     Key = "steer_queued_lost"
	SteerWithdrawFailed Key = "steer_withdraw_failed"
	AttachmentSaveFail  Key = "attachment_save_failed"
	QueueFull           Key = "queue_full"
	CodeBuddyRefusal    Key = "codebuddy_refusal"
	WaitingSubagents    Key = "waiting_subagents"
	WaitingSubagentsN   Key = "waiting_subagents_n"

	// Agent process recycling and the turn watchdog.
	RecycleUnresponsive Key = "recycle_unresponsive"
	RecycleResumed      Key = "recycle_resumed"
	RecycleLongRunning  Key = "recycle_long_running"
	RecycleAuthChanged  Key = "recycle_auth_changed"
	WatchdogLoop        Key = "watchdog_loop"
	WatchdogMaxTime     Key = "watchdog_max_time"
	WatchdogIdle        Key = "watchdog_idle"
	WatchdogStuck       Key = "watchdog_stuck"
	WatchdogStopped     Key = "watchdog_stopped"
	TurnTimedOut        Key = "turn_timed_out"
	StallContinue       Key = "stall_continue"
	LoopContinue        Key = "loop_continue"

	// Prompt framing the Agent reads.
	EarlierConversation Key = "earlier_conversation"
	CurrentUserMessage  Key = "current_user_message"
	AttachmentsNote     Key = "attachments_note"
	AttachmentsCurrent  Key = "attachments_current"
	AttachmentsHistory  Key = "attachments_history"
	TranscriptUser      Key = "transcript_user"

	// Chat commands.
	CommandAlone       Key = "command_alone"
	CommandNewDone     Key = "command_new_done"
	CommandCompactDone Key = "command_compact_done"
	SkillNameRequired  Key = "skill_name_required"
	SkillNameInvalid   Key = "skill_name_invalid"
	SkillMissing       Key = "skill_missing"
	SkillUse           Key = "skill_use"

	// Model selection.
	ModelAuto                 Key = "model_auto"
	ModelNotConfigured        Key = "model_not_configured"
	ModelEffortUnsupported    Key = "model_effort_unsupported"
	ModelTierUnsupported      Key = "model_tier_unsupported"
	ChatLimitReached          Key = "chat_limit_reached"
	DefaultChatUndeletable    Key = "default_chat_undeletable"
	ToolModelMissing          Key = "tool_model_missing"
	ToolEffortUnsupported     Key = "tool_effort_unsupported"
	ToolEffortUnavailable     Key = "tool_effort_unavailable"
	CursorAutoNoOptions       Key = "cursor_auto_no_options"
	CursorModelMissing        Key = "cursor_model_missing"
	CursorEffortUnavailable   Key = "cursor_effort_unavailable"
	CursorEffortUnsupported   Key = "cursor_effort_unsupported"
	CursorNoFast              Key = "cursor_no_fast"
	CursorTierUnsupported     Key = "cursor_tier_unsupported"
	CursorComboUnsupported    Key = "cursor_combo_unsupported"
	CursorMCPInvalid          Key = "cursor_mcp_invalid"
	CursorModelsInvalid       Key = "cursor_models_invalid"
	CursorNeedsKey            Key = "cursor_needs_key"
	CursorConfigRoot          Key = "cursor_config_root"
	CursorNeedsNode           Key = "cursor_needs_node"
	CursorSDKMissing          Key = "cursor_sdk_missing"
	CursorBridgeStartExit     Key = "cursor_bridge_start_exit"
	CursorNoAgentID           Key = "cursor_no_agent_id"
	CursorBridgeExited        Key = "cursor_bridge_exited"
	CursorBridgeTurnExit      Key = "cursor_bridge_turn_exit"
	CursorTurnFailed          Key = "cursor_turn_failed"
	CursorExited              Key = "cursor_exited"
	CodexLoginRepaste         Key = "codex_login_repaste"
	CodexConnectionAuthFailed Key = "codex_connection_auth_failed"
	CodexSteerNoReply         Key = "codex_steer_no_reply"
	CodexExited               Key = "codex_exited"
	CodexTurnFailed           Key = "codex_turn_failed"
	OpenCodeExited            Key = "opencode_exited"
	PiExited                  Key = "pi_exited"
	PiRetryFailed             Key = "pi_retry_failed"
	PiRequestFailed           Key = "pi_request_failed"
	KimiMissingKey            Key = "kimi_missing_key"
	KimiSiteMismatch          Key = "kimi_site_mismatch"
	KimiModelUnavailable      Key = "kimi_model_unavailable"
	KimiUnknownSite           Key = "kimi_unknown_site"
	KimiCodingPlanOnly        Key = "kimi_coding_plan_only"

	// Desktop MCP.
	DesktopInstructions     Key = "desktop_instructions"
	DesktopMissing          Key = "desktop_missing"
	DesktopUserControl      Key = "desktop_user_control"
	DesktopTurnEnded        Key = "desktop_turn_ended"
	DesktopTabUnclaimed     Key = "desktop_tab_unclaimed"
	DesktopTabMissing       Key = "desktop_tab_missing"
	DesktopTabBusy          Key = "desktop_tab_busy"
	DesktopBlenderBusy      Key = "desktop_blender_busy"
	DesktopReview           Key = "desktop_review"
	DesktopChatBusy         Key = "desktop_chat_busy"
	DesktopToolScreenshot   Key = "desktop_tool_screenshot"
	DesktopRegionX          Key = "desktop_region_x"
	DesktopRegionY          Key = "desktop_region_y"
	DesktopRegionWidth      Key = "desktop_region_width"
	DesktopRegionHeight     Key = "desktop_region_height"
	DesktopToolListWindows  Key = "desktop_tool_list_windows"
	DesktopToolListApps     Key = "desktop_tool_list_apps"
	DesktopToolMove         Key = "desktop_tool_move"
	DesktopScreenXPixels    Key = "desktop_screen_x_pixels"
	DesktopScreenYPixels    Key = "desktop_screen_y_pixels"
	DesktopToolWait         Key = "desktop_tool_wait"
	DesktopToolClick        Key = "desktop_tool_click"
	DesktopToolDrag         Key = "desktop_tool_drag"
	DesktopFromX            Key = "desktop_from_x"
	DesktopFromY            Key = "desktop_from_y"
	DesktopToX              Key = "desktop_to_x"
	DesktopToY              Key = "desktop_to_y"
	DesktopToolTypeText     Key = "desktop_tool_type_text"
	DesktopTextToType       Key = "desktop_text_to_type"
	DesktopToolKey          Key = "desktop_tool_key"
	DesktopKeyNames         Key = "desktop_key_names"
	DesktopToolScroll       Key = "desktop_tool_scroll"
	DesktopScreenX          Key = "desktop_screen_x"
	DesktopScreenY          Key = "desktop_screen_y"
	DesktopToolFocusWindow  Key = "desktop_tool_focus_window"
	DesktopWindowIDExample  Key = "desktop_window_id_example"
	DesktopWindowTitlePart  Key = "desktop_window_title_part"
	DesktopToolLaunchApp    Key = "desktop_tool_launch_app"
	DesktopAppID            Key = "desktop_app_id"
	DesktopArgMissing       Key = "desktop_arg_missing"
	DesktopArgNotInt        Key = "desktop_arg_not_int"
	DesktopArgRange         Key = "desktop_arg_range"
	DesktopArgNotString     Key = "desktop_arg_not_string"
	DesktopArgNotBool       Key = "desktop_arg_not_bool"
	DesktopUnknownTool      Key = "desktop_unknown_tool"
	DesktopArgsNotObject    Key = "desktop_args_not_object"
	DesktopXdotoolFailed    Key = "desktop_xdotool_failed"
	DesktopMoved            Key = "desktop_moved"
	DesktopWaitRange        Key = "desktop_wait_range"
	DesktopWaitCancelled    Key = "desktop_wait_cancelled"
	DesktopWaited           Key = "desktop_waited"
	DesktopButtonInvalid    Key = "desktop_button_invalid"
	DesktopClicked          Key = "desktop_clicked"
	DesktopDragged          Key = "desktop_dragged"
	DesktopTextMissing      Key = "desktop_text_missing"
	DesktopTyped            Key = "desktop_typed"
	DesktopKeysInvalid      Key = "desktop_keys_invalid"
	DesktopKeysPressed      Key = "desktop_keys_pressed"
	DesktopDirectionInvalid Key = "desktop_direction_invalid"
	DesktopAmountRange      Key = "desktop_amount_range"
	DesktopScrolled         Key = "desktop_scrolled"
	DesktopWindowNotFound   Key = "desktop_window_not_found"
	DesktopWindowActivated  Key = "desktop_window_activated"
	DesktopWindowIDInvalid  Key = "desktop_window_id_invalid"
	DesktopTitleNotFound    Key = "desktop_title_not_found"
	DesktopTitleActivated   Key = "desktop_title_activated"
	DesktopWindowRequired   Key = "desktop_window_required"
	DesktopAppMissing       Key = "desktop_app_missing"
	DesktopLaunchFailed     Key = "desktop_launch_failed"
	DesktopLaunched         Key = "desktop_launched"
	DesktopRegionNotObject  Key = "desktop_region_not_object"
	DesktopRegionEmpty      Key = "desktop_region_empty"
	DesktopScreenshotFailed Key = "desktop_screenshot_failed"
	DesktopScreenSize       Key = "desktop_screen_size"
	DesktopReadShotFailed   Key = "desktop_read_shot_failed"
	DesktopRegionOutside    Key = "desktop_region_outside"
	DesktopEncodeFailed     Key = "desktop_encode_failed"
	DesktopRegionSize       Key = "desktop_region_size"
	DesktopListFailed       Key = "desktop_list_failed"
)

var en = map[Key]string{
	AgentPipeBroken:     "The Agent process exited or can no longer take input (broken pipe). Check the agent stderr in the terminal running the backend, make sure the Agent starts and is signed in, then reconnect.",
	AgentStdoutClosed:   "Communication with the Agent ended (stdout closed). Reconnect to continue.",
	WaitTimedOut:        "Timed out waiting: make sure the Agent starts and is signed in, then try again.",
	OperationCancelled:  "The operation was cancelled (the session may be reconnecting or may have ended).",
	AgentProcessEnded:   "The Agent process ended.",
	ExitCode:            "exit code %d",
	ExitCodeSuffix:      " Exit code %d.",
	CheckAgentStderr:    " Check the full agent stderr in the terminal running the backend;",
	CheckAgentLogin:     " make sure the agent CLI runs and is logged in or has an API key.",
	AgentExitedRetry:    "The Agent process exited unexpectedly and this turn did not finish; you can retry the message",
	OneshotSessionEnded: "The Agent session ended (one-shot: each turn runs its own process).",
	ReconnectAgent:      " Reconnect the Agent to continue.",
	AgentRebuildFailed:  "Rebuilding the Agent process failed. Reconnect the Agent to continue.",
	MultiTabCancelled:   "Connection cancelled: do not connect several tabs to the same service; keep one page open and reload it.",
	SteerMalformed:      "The steering message is malformed",
	PermissionMalformed: "The permission response is malformed",
	UnknownOperation:    "Unknown operation: %s",
	SteerUnconfirmed:    "Could not confirm the steering message was delivered: %w",
	SteerNotDelivered:   "The steering message was not delivered",
	SteerUnconfirmedEnd: "Could not confirm at the end of the turn whether the steering message was delivered",
	SteerQueuedLost:     "A steering message queued at the end of the turn could not be delivered: %v",
	SteerWithdrawFailed: "Could not withdraw a steering message delivered after the previous turn ended: %w",
	AttachmentSaveFail:  "Saving the attachment failed: %s",
	QueueFull:           "The message queue is full (at most %d messages); wait for the current reply to finish before sending",
	CodeBuddyRefusal:    "The Agent refused this turn (refusal). For CodeBuddy this usually means an invalid API key or a mismatched region: check CODEBUDDY_API_KEY (iOA: https://tencent.sso.copilot.tencent.com/profile/keys) and set CODEBUDDY_INTERNET_ENVIRONMENT=ioa, or unset CODEBUDDY_API_KEY and run codebuddy login.",
	WaitingSubagents:    "Waiting for sub-Agents to finish",
	WaitingSubagentsN:   "Waiting for %d sub-Agents to finish",

	RecycleUnresponsive: "the Agent session failed its readiness check",
	RecycleResumed:      "the sandbox resumed from sleep",
	RecycleLongRunning:  "the Agent process has run for more than %s",
	RecycleAuthChanged:  "the Agent's login or configuration files changed",
	WatchdogLoop:        "the same tool call ran %d times in a row (%s)",
	WatchdogMaxTime:     "the turn ran longer than %s",
	WatchdogIdle:        "no output, CPU or disk activity for %s",
	WatchdogStuck:       "%w: %s; the Agent looked stuck, so the turn was stopped",
	WatchdogStopped:     "%w: %s; the turn was stopped",
	TurnTimedOut:        "The turn timed out and was stopped",
	StallContinue:       "The previous step was stopped after a stretch with no output, CPU or disk activity, and its foreground process has exited. Files already written to the workspace are still there. If you need a long-running service, put it in the background with setsid nohup <command> </dev/null >log 2>&1 &, then finish from where it stopped instead of starting over.",
	LoopContinue:        "The previous step was stopped because it kept repeating the same tool call with identical arguments. Files already written to the workspace are still there. Do not repeat that call: first work out why it did not do what you expected, take another approach, then finish from where it stopped.",

	EarlierConversation: "Earlier conversation (excerpt):\n",
	CurrentUserMessage:  "The user's message this turn:\n",
	AttachmentsNote:     "(A note added by the system, not part of the user's message; do not rewrite or repeat it. To read an attachment, open the local path below with a file-reading tool; the files stay at these paths for the rest of the conversation.)\n",
	AttachmentsCurrent:  "Attachments the user uploaded this turn:",
	AttachmentsHistory:  "Attachments uploaded earlier in the conversation:",
	TranscriptUser:      "User: ",

	CommandAlone:       "Send /new or /compact on its own",
	CommandNewDone:     "Started a new conversation.",
	CommandCompactDone: "Compacted the context. The next message will carry an excerpt of the recent conversation.",
	SkillNameRequired:  "Enter /skill and a skill name",
	SkillNameInvalid:   "Invalid skill name %q",
	SkillMissing:       "This Agent has no skill named %q",
	SkillUse:           "Use the skill %q this turn; read %q first. Relative paths in the skill are relative to %q.",

	ModelAuto:                 "Auto",
	ModelNotConfigured:        "This model is not in the current configuration",
	ModelEffortUnsupported:    "This model does not support the selected reasoning effort",
	ModelTierUnsupported:      "This model does not support the selected speed tier",
	ChatLimitReached:          "The session limit has been reached",
	DefaultChatUndeletable:    "The default session cannot be deleted",
	ToolModelMissing:          "%s does not offer the model %q",
	ToolEffortUnsupported:     "%s does not support the reasoning effort %q",
	ToolEffortUnavailable:     "%s does not support setting a reasoning effort",
	CursorAutoNoOptions:       "Cursor cannot take a reasoning effort or speed tier when it picks the model automatically",
	CursorModelMissing:        "Cursor does not offer the model %q; choose another in the model configuration",
	CursorEffortUnavailable:   "The Cursor model %s does not support setting a reasoning effort",
	CursorEffortUnsupported:   "The Cursor model %s does not support the reasoning effort %q",
	CursorNoFast:              "The Cursor model %s has no fast tier",
	CursorTierUnsupported:     "Cursor does not support the speed tier %q",
	CursorComboUnsupported:    "The Cursor model %s has no such combination (%s)",
	CursorMCPInvalid:          "The Cursor MCP configuration cannot be parsed: %w",
	CursorModelsInvalid:       "The Cursor model list cannot be parsed: %w",
	CursorNeedsKey:            "Cursor needs CURSOR_API_KEY",
	CursorConfigRoot:          "@cursor/sdk reads only %s and does not support CONFIG_ROOT=%s; set the Agent's configuration directory to %s",
	CursorNeedsNode:           "Cursor needs Node.js (%s): %w",
	CursorSDKMissing:          "The sandbox image has no @cursor/sdk (%s); rebuild the image with cursor in AGENT_PROVIDERS: %w",
	CursorBridgeStartExit:     "The Cursor SDK bridge exited while starting: %s",
	CursorNoAgentID:           "The Cursor SDK returned no agent id",
	CursorBridgeExited:        "The Cursor SDK bridge exited: %s",
	CursorBridgeTurnExit:      "The Cursor SDK bridge exited during the turn: %s",
	CursorTurnFailed:          "The Cursor turn failed: %s",
	CursorExited:              "Cursor exited.",
	CodexLoginRepaste:         "The Codex login expired or cannot be refreshed. Sign in to ChatGPT again with a device code in the installation credentials, or re-paste the login file (~/.codex/auth.json).",
	CodexConnectionAuthFailed: "Codex could not authenticate with the model connection; check the selected model's API key",
	CodexSteerNoReply:         "Could not confirm the steering message was delivered: Codex did not answer and the turn has not recorded this input",
	CodexExited:               "The Codex app-server exited.",
	CodexTurnFailed:           "This Codex turn failed",
	OpenCodeExited:            "OpenCode serve exited.",
	PiExited:                  "Pi exited.",
	PiRetryFailed:             "Pi's automatic retry failed",
	PiRequestFailed:           "Pi's model request failed",
	KimiMissingKey:            "Kimi Code needs a Coding Plan API key: set GRASP_KIMI_CODE_API_KEY in the installation credentials",
	KimiSiteMismatch:          "The key must match the selected site: use a Coding Plan API key from kimi.com/code/console (China) or kimi.ai/code/console (international).",
	KimiModelUnavailable:      "The model is unavailable: make sure the model ID exists on the selected site and this account can use it.",
	KimiUnknownSite:           "Unknown Kimi Code service site",
	KimiCodingPlanOnly:        "Kimi Code uses only the Coding Plan and does not accept a custom model endpoint",

	DesktopInstructions:     "Grasp cloud desktop (desktop MCP).\n- When the user asks to use the desktop UI or to verify a system file picker, take a screenshot first to find the position, then act with move / click / type_text / key and verify the result.\n- For other tasks prefer the command line; list_apps shows each app's cli field. Apps with their own MCP (such as Blender) can be driven through its tools. Use this MCP when you need the mouse and keyboard.\n- Screenshots and mouse and keyboard use full-screen pixel coordinates. A partial screenshot states where it sits on the screen. While the user has taken over, mouse and keyboard tools return \"the user is in control\"; screenshots and window and app lists still work.",
	DesktopMissing:          "This image has no desktop (/etc/grasp-desktop is missing). Use a desktop image, or finish the task with the command line and the browser MCP.",
	DesktopUserControl:      "The user controls the desktop. Wait until control is returned. Desktop screenshots and window lists remain available.",
	DesktopTurnEnded:        "This turn ended before the browser action could start. No action was sent.",
	DesktopTabUnclaimed:     "Chrome opened a page but its ownership could not be confirmed. List pages and verify the result before opening another page.",
	DesktopTabMissing:       "Could not identify the browser tab. List pages again before retrying.",
	DesktopTabBusy:          "Another chat is using this tab. Open your own with new_page or retry later.",
	DesktopBlenderBusy:      "Blender is processing another tool call. Retry after it finishes.",
	DesktopReview:           "The user returned control. Take a fresh desktop screenshot before desktop input, or a snapshot of the target tab before interacting with that tab.",
	DesktopChatBusy:         "Desktop input is busy or unavailable. Another chat may be using the browser or desktop. Retry after %d minutes of inactivity. Desktop screenshots and window lists remain available.",
	DesktopToolScreenshot:   "Capture the whole desktop or a region (PNG). Returns the screen size and the captured region's position; mouse and keyboard use full-screen coordinates.",
	DesktopRegionX:          "Region's top-left x in pixels",
	DesktopRegionY:          "Region's top-left y in pixels",
	DesktopRegionWidth:      "Region width",
	DesktopRegionHeight:     "Region height",
	DesktopToolListWindows:  "List desktop windows: window id, position, size and title.",
	DesktopToolListApps:     "List installed desktop apps and their command-line usage (cli).",
	DesktopToolMove:         "Move the mouse pointer to screen coordinates, which can trigger hover. Refused while the user has taken over.",
	DesktopScreenXPixels:    "Screen x in pixels",
	DesktopScreenYPixels:    "Screen y in pixels",
	DesktopToolWait:         "Wait briefly for the UI to update, up to 5 seconds; can be cancelled.",
	DesktopToolClick:        "Click at screen coordinates. Refused while the user has taken over.",
	DesktopToolDrag:         "Drag with the left button held from one point to another. Refused while the user has taken over.",
	DesktopFromX:            "Start x",
	DesktopFromY:            "Start y",
	DesktopToX:              "End x",
	DesktopToY:              "End y",
	DesktopToolTypeText:     "Type text, including Chinese, into the focused element. Unavailable while the user controls the desktop.",
	DesktopTextToType:       "Text to type",
	DesktopToolKey:          "Press a key or key combination, such as ctrl+s, Return or alt+F4; separate several with spaces. Refused while the user has taken over.",
	DesktopKeyNames:         "xdotool key names",
	DesktopToolScroll:       "Scroll at screen coordinates. Refused while the user has taken over.",
	DesktopScreenX:          "Screen x",
	DesktopScreenY:          "Screen y",
	DesktopToolFocusWindow:  "Activate a window (by list_windows window_id or part of its title). Refused while the user has taken over.",
	DesktopWindowIDExample:  "Such as 0x03a00007",
	DesktopWindowTitlePart:  "Part of the window title",
	DesktopToolLaunchApp:    "Launch an app by its list_apps id. Refused while the user has taken over.",
	DesktopAppID:            "App id",
	DesktopArgMissing:       "Missing argument %s",
	DesktopArgNotInt:        "Argument %s must be an integer",
	DesktopArgRange:         "Argument %s is outside 0–%d",
	DesktopArgNotString:     "Argument %s must be a string",
	DesktopArgNotBool:       "Argument %s must be a boolean",
	DesktopUnknownTool:      "Unknown tool: %s",
	DesktopArgsNotObject:    "Arguments must be a JSON object",
	DesktopXdotoolFailed:    "xdotool failed: %v %s",
	DesktopMoved:            "Moved the mouse to (%d, %d)",
	DesktopWaitRange:        "Argument milliseconds is outside 1–%d",
	DesktopWaitCancelled:    "The wait was cancelled: %w",
	DesktopWaited:           "Waited %d ms",
	DesktopButtonInvalid:    "Argument button must be left, middle or right",
	DesktopClicked:          "Clicked (%d, %d)",
	DesktopDragged:          "Dragged from (%d, %d) to (%d, %d)",
	DesktopTextMissing:      "Missing argument text",
	DesktopTyped:            "Typed %d characters",
	DesktopKeysInvalid:      "Argument keys is invalid: use xdotool key names such as ctrl+s or Return",
	DesktopKeysPressed:      "Pressed %s",
	DesktopDirectionInvalid: "Argument direction must be up, down, left or right",
	DesktopAmountRange:      "Argument amount is outside 1–20",
	DesktopScrolled:         "At (%d, %d), scrolled %s by %d steps",
	DesktopWindowNotFound:   "No window %s was found: %v %s",
	DesktopWindowActivated:  "Activated window %s",
	DesktopWindowIDInvalid:  "Argument window_id is invalid; it looks like 0x03a00007",
	DesktopTitleNotFound:    "No window with \"%s\" in its title was found: %v %s",
	DesktopTitleActivated:   "Activated window \"%s\"",
	DesktopWindowRequired:   "window_id or title is required",
	DesktopAppMissing:       "App not installed: %s (list_apps shows the available ids)",
	DesktopLaunchFailed:     "Launching %s failed: %v",
	DesktopLaunched:         "Launched %s; take a screenshot shortly to confirm its window",
	DesktopRegionNotObject:  "Argument region must be a JSON object",
	DesktopRegionEmpty:      "The region's width and height must be greater than 0",
	DesktopScreenshotFailed: "The screenshot failed: %v",
	DesktopScreenSize:       "Screen %dx%d pixels; click and the other tools use the same coordinates.",
	DesktopReadShotFailed:   "Reading the screenshot failed: %w",
	DesktopRegionOutside:    "The screenshot region falls outside the %dx%d-pixel screen",
	DesktopEncodeFailed:     "Encoding the partial screenshot failed: %w",
	DesktopRegionSize:       "Screen %dx%d pixels. Captured region x=%d, y=%d, width=%d, height=%d. Mouse and keyboard use full-screen coordinates.",
	DesktopListFailed:       "Listing windows failed: %v",
}
