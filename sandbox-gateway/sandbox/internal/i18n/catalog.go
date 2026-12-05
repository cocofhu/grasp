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
	RecycleResumed     Key = "recycle_resumed"
	RecycleLongRunning Key = "recycle_long_running"
	RecycleAuthChanged Key = "recycle_auth_changed"
	RecycleMCPChanged  Key = "recycle_mcp_changed"
	WatchdogLoop       Key = "watchdog_loop"
	WatchdogMaxTime    Key = "watchdog_max_time"
	WatchdogIdle       Key = "watchdog_idle"
	WatchdogStuck      Key = "watchdog_stuck"
	WatchdogStopped    Key = "watchdog_stopped"
	TurnTimedOut       Key = "turn_timed_out"
	StallContinue      Key = "stall_continue"
	LoopContinue       Key = "loop_continue"

	// Prompt framing the Agent reads.
	BrowserUploadIntro  Key = "browser_upload_intro"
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

var zh = map[Key]string{
	AgentPipeBroken:     "Agent 子进程已退出或无法再接收指令（管道已断）。请在本机终端查看「agent stderr」；确认 Agent 可正常启动并已完成鉴权，然后侧栏重新连接。",
	AgentStdoutClosed:   "与 Agent 的通信已结束（stdout 已关闭），请重新连接。",
	WaitTimedOut:        "等待超时：请确认 Agent 可正常启动并已完成鉴权，然后重试。",
	OperationCancelled:  "操作已取消（可能正在重新连接或会话已结束）。",
	AgentProcessEnded:   "Agent 子进程已结束。",
	ExitCode:            "退出码=%d",
	ExitCodeSuffix:      " 退出码=%d。",
	CheckAgentStderr:    " 请在运行 backend 的同一终端查看「agent stderr」完整输出；",
	CheckAgentLogin:     "确认 agent CLI 可运行且已完成 login 或配置 API 密钥。",
	AgentExitedRetry:    "Agent 进程意外退出，本轮未完成，可重试这条消息",
	OneshotSessionEnded: "Agent 会话已结束（one-shot：每轮独立进程）。",
	ReconnectAgent:      " 请重新连接 Agent 后继续。",
	AgentRebuildFailed:  "Agent 进程重建失败。 请重新连接 Agent 后继续。",
	MultiTabCancelled:   "连接被取消：请勿多标签同时连同一服务；请只保留一个页面并刷新。",
	SteerMalformed:      "引导消息格式错误",
	PermissionMalformed: "权限响应格式错误",
	UnknownOperation:    "未知操作: %s",
	SteerUnconfirmed:    "无法确认引导是否送达: %w",
	SteerNotDelivered:   "引导未送达",
	SteerUnconfirmedEnd: "回合结束时无法确认引导是否送达",
	SteerQueuedLost:     "回合结束时排队的引导无法送达: %v",
	SteerWithdrawFailed: "无法撤回上一回合结束后送达的引导: %w",
	AttachmentSaveFail:  "附件保存失败: %s",
	QueueFull:           "消息队列已满（最多 %d 条），请等待当前回复结束后再发",
	CodeBuddyRefusal:    "Agent 拒绝本轮请求（refusal）。CodeBuddy 多为 API Key 无效或区域不匹配：请确认 CODEBUDDY_API_KEY（iOA 站：https://tencent.sso.copilot.tencent.com/profile/keys），并设置 CODEBUDDY_INTERNET_ENVIRONMENT=ioa；也可 unset CODEBUDDY_API_KEY 后执行 codebuddy login。",
	WaitingSubagents:    "等待子 Agent 完成",
	WaitingSubagentsN:   "等待 %d 个子 Agent 完成",

	RecycleResumed:     "沙箱从休眠中恢复",
	RecycleLongRunning: "Agent 进程已运行超过 %s",
	RecycleAuthChanged: "Agent 的登录或配置文件已更新",
	RecycleMCPChanged:  "MCP 服务的工具列表已变化",
	WatchdogLoop:       "连续 %d 次执行同一个工具调用（%s）",
	WatchdogMaxTime:    "回合总时长超过 %s",
	WatchdogIdle:       "连续 %s 没有任何输出、CPU 或磁盘活动",
	WatchdogStuck:      "%w: %s，判定 Agent 卡住，回合已停止",
	WatchdogStopped:    "%w: %s，回合已停止",
	TurnTimedOut:       "回合超时被终止",
	StallContinue:      "上一段因为连续没有任何输出、CPU 或磁盘活动已被终止，前台进程已经退出。工作区里已经写好的文件都还在。如果需要常驻服务，请用 setsid nohup <命令> </dev/null >日志 2>&1 & 放到后台，再从中断的地方接着做完，不要从头开始。",
	LoopContinue:       "上一段在反复执行同一个工具调用（参数完全相同），已被终止。工作区里已经写好的文件都还在。不要再重复这个调用：先看清它为什么没有达到预期，换一种做法，再从中断的地方接着做完。",

	BrowserUploadIntro:  "## 沙箱浏览器网页上传\n在沙箱的有头 Chromium 中操作网页上传时,用 chrome-devtools 的 take_snapshot 定位目标页的文件框或选择文件按钮。确认用户指定的沙箱文件存在且可读,再把其绝对路径交给 upload_file。聊天附件路径见 attached_files。\n通过页面控件完成提交或等待自动上传,核实页面上的文件名与结果。结果未知时先读取页面状态再决定是否重试。文件不明确时询问用户,受阻时说明原因。验证系统文件选择器时用桌面键鼠和截图。",
	EarlierConversation: "此前对话（节选）：\n",
	CurrentUserMessage:  "本轮用户消息：\n",
	AttachmentsNote:     "（系统附加说明，不属于用户消息正文，不要改写或复述本段。需要了解附件内容时，用读文件工具打开下列本地路径；这些文件在后续对话中仍保留在原路径。）\n",
	AttachmentsCurrent:  "本轮用户上传的附件：",
	AttachmentsHistory:  "此前对话中上传的附件：",
	TranscriptUser:      "用户：",

	CommandAlone:       "请单独发送 /new 或 /compact",
	CommandNewDone:     "已开启新对话。",
	CommandCompactDone: "已压缩上下文。下一条消息将带上近期对话摘录。",
	SkillNameRequired:  "请输入 /skill 和 skill 名称",
	SkillNameInvalid:   "无效的 skill 名称 %q",
	SkillMissing:       "当前 Agent 没有名为 %q 的 skill",
	SkillUse:           "本轮请使用 skill %q，先阅读 %q。skill 中的相对路径以 %q 为基准。",

	ModelAuto:                 "自动",
	ModelNotConfigured:        "该模型不在当前配置中",
	ModelEffortUnsupported:    "该模型不支持所选思考强度",
	ModelTierUnsupported:      "该模型不支持所选速度档位",
	ChatLimitReached:          "会话数已达上限",
	DefaultChatUndeletable:    "默认会话不可删除",
	ToolModelMissing:          "%s 不提供模型 %q",
	ToolEffortUnsupported:     "%s 不支持思考强度 %q",
	ToolEffortUnavailable:     "%s 不支持设置思考强度",
	CursorAutoNoOptions:       "Cursor 自动选择模型时不能指定思考强度或速度档位",
	CursorModelMissing:        "Cursor 不提供模型 %q，请在模型配置里重新选择",
	CursorEffortUnavailable:   "Cursor 模型 %s 不支持设置思考强度",
	CursorEffortUnsupported:   "Cursor 模型 %s 不支持思考强度 %q",
	CursorNoFast:              "Cursor 模型 %s 没有 fast 档位",
	CursorTierUnsupported:     "Cursor 不支持速度档位 %q",
	CursorComboUnsupported:    "Cursor 模型 %s 没有这个组合（%s）",
	CursorMCPInvalid:          "Cursor MCP 配置无法解析: %w",
	CursorModelsInvalid:       "Cursor 模型列表无法解析: %w",
	CursorNeedsKey:            "Cursor 需要 CURSOR_API_KEY",
	CursorConfigRoot:          "@cursor/sdk 只读取 %s，不支持 CONFIG_ROOT=%s；请把 Agent 的配置目录设为 %s",
	CursorNeedsNode:           "Cursor 需要 Node.js（%s）: %w",
	CursorSDKMissing:          "沙箱镜像缺少 @cursor/sdk（%s）；请用包含 cursor 的 AGENT_PROVIDERS 重建镜像: %w",
	CursorBridgeStartExit:     "Cursor SDK 桥接进程启动时退出: %s",
	CursorNoAgentID:           "Cursor SDK 没有返回 agent id",
	CursorBridgeExited:        "Cursor SDK 桥接进程已退出: %s",
	CursorBridgeTurnExit:      "Cursor SDK 桥接进程在回合中退出: %s",
	CursorTurnFailed:          "Cursor 回合失败: %s",
	CursorExited:              "Cursor 已退出。",
	CodexLoginRepaste:         "Codex 登录已失效或无法刷新，请在工作区凭据中用设备码重新登录 ChatGPT，或请重新粘贴登录文件（~/.codex/auth.json）",
	CodexConnectionAuthFailed: "Codex 模型连接认证失败，请检查所选模型 API Key",
	CodexSteerNoReply:         "无法确认引导是否送达：Codex 未应答且回合尚未记录这条输入",
	CodexExited:               "Codex app-server 已退出。",
	CodexTurnFailed:           "Codex 本轮执行失败",
	OpenCodeExited:            "OpenCode serve 已退出。",
	PiExited:                  "Pi 已退出。",
	PiRetryFailed:             "Pi 自动重试失败",
	PiRequestFailed:           "Pi 模型请求失败",
	KimiMissingKey:            "需要 Kimi Code 的 Coding Plan API Key：请在工作区凭据中配置 GRASP_KIMI_CODE_API_KEY",
	KimiSiteMismatch:          "密钥需与所选站点一致：请使用国内站 kimi.com/code/console 或国际站 kimi.ai/code/console 的 Coding Plan API Key。",
	KimiModelUnavailable:      "模型不可用：请确认模型 ID 在所选站点存在，且当前账号可以使用。",
	KimiUnknownSite:           "未知的 Kimi Code 服务站点",
	KimiCodingPlanOnly:        "Kimi Code 只使用 Coding Plan，不接受自定义模型接口",

	DesktopInstructions:     "Grasp 云电脑（desktop MCP）。\n- 用户要求使用桌面界面或验证系统文件选择器时，先 screenshot 确认位置，再用 move / click / type_text / key 操作并验证结果。\n- 其他任务命令行优先，可用 list_apps 查看应用的 cli 字段。有专属 MCP 的应用（如 Blender）可用其工具操作。需要键鼠时用本 MCP。\n- 截图和键鼠使用整屏像素坐标。局部截图会标明它在整屏中的位置。用户接管时键鼠类工具会返回「用户正在控制」。此时仍可截图、列出窗口和应用。",
	DesktopMissing:          "当前镜像没有桌面（缺少 /etc/grasp-desktop）。请改用桌面镜像，或用命令行与浏览器 MCP 完成任务。",
	DesktopUserControl:      "用户正在控制桌面，键鼠操作已被拒绝。请稍后重试；截图与列表类工具仍可使用。",
	DesktopToolScreenshot:   "截取整个桌面或指定区域（PNG）。返回屏幕尺寸和所截区域的位置，键鼠使用整屏坐标。",
	DesktopRegionX:          "区域左上角 x 像素",
	DesktopRegionY:          "区域左上角 y 像素",
	DesktopRegionWidth:      "区域宽度",
	DesktopRegionHeight:     "区域高度",
	DesktopToolListWindows:  "列出桌面窗口：窗口 id、位置、尺寸与标题。",
	DesktopToolListApps:     "列出已安装的桌面应用及其命令行用法（cli）。",
	DesktopToolMove:         "将鼠标指针移到屏幕坐标，可触发悬停。用户接管时拒绝。",
	DesktopScreenXPixels:    "屏幕 x 像素",
	DesktopScreenYPixels:    "屏幕 y 像素",
	DesktopToolWait:         "短暂等待界面更新，最长 5 秒，可取消。",
	DesktopToolClick:        "在屏幕坐标处点击。用户接管时拒绝。",
	DesktopToolDrag:         "按住左键从一点拖到另一点。用户接管时拒绝。",
	DesktopFromX:            "起点 x",
	DesktopFromY:            "起点 y",
	DesktopToX:              "终点 x",
	DesktopToY:              "终点 y",
	DesktopToolTypeText:     "向当前焦点输入文本（支持中文）。用户接管时拒绝。",
	DesktopTextToType:       "要输入的文本",
	DesktopToolKey:          "按键或组合键，如 ctrl+s、Return、alt+F4；多个用空格分隔。用户接管时拒绝。",
	DesktopKeyNames:         "xdotool 键名",
	DesktopToolScroll:       "在屏幕坐标处滚动。用户接管时拒绝。",
	DesktopScreenX:          "屏幕 x",
	DesktopScreenY:          "屏幕 y",
	DesktopToolFocusWindow:  "激活窗口（按 list_windows 的 window_id 或标题片段）。用户接管时拒绝。",
	DesktopWindowIDExample:  "如 0x03a00007",
	DesktopWindowTitlePart:  "窗口标题片段",
	DesktopToolLaunchApp:    "按 list_apps 的 id 启动应用。用户接管时拒绝。",
	DesktopAppID:            "应用 id",
	DesktopArgMissing:       "缺少参数 %s",
	DesktopArgNotInt:        "参数 %s 必须是整数",
	DesktopArgRange:         "参数 %s 超出范围 0–%d",
	DesktopArgNotString:     "参数 %s 必须是字符串",
	DesktopArgNotBool:       "参数 %s 必须是布尔值",
	DesktopUnknownTool:      "未知工具：%s",
	DesktopArgsNotObject:    "参数必须是 JSON 对象",
	DesktopXdotoolFailed:    "xdotool 失败：%v %s",
	DesktopMoved:            "鼠标已移到 (%d, %d)",
	DesktopWaitRange:        "参数 milliseconds 超出范围 1–%d",
	DesktopWaitCancelled:    "等待已取消：%w",
	DesktopWaited:           "已等待 %d 毫秒",
	DesktopButtonInvalid:    "参数 button 只能是 left、middle 或 right",
	DesktopClicked:          "已点击 (%d, %d)",
	DesktopDragged:          "已从 (%d, %d) 拖到 (%d, %d)",
	DesktopTextMissing:      "缺少参数 text",
	DesktopTyped:            "已输入 %d 个字符",
	DesktopKeysInvalid:      "参数 keys 无效：用 xdotool 键名，如 ctrl+s 或 Return",
	DesktopKeysPressed:      "已按键 %s",
	DesktopDirectionInvalid: "参数 direction 只能是 up、down、left 或 right",
	DesktopAmountRange:      "参数 amount 超出范围 1–20",
	DesktopScrolled:         "已在 (%d, %d) 向 %s 滚动 %d 格",
	DesktopWindowNotFound:   "没有找到窗口 %s：%v %s",
	DesktopWindowActivated:  "已激活窗口 %s",
	DesktopWindowIDInvalid:  "参数 window_id 无效，应形如 0x03a00007",
	DesktopTitleNotFound:    "没有找到标题含「%s」的窗口：%v %s",
	DesktopTitleActivated:   "已激活窗口「%s」",
	DesktopWindowRequired:   "需要 window_id 或 title",
	DesktopAppMissing:       "未安装的应用：%s（用 list_apps 查看可用 id）",
	DesktopLaunchFailed:     "启动 %s 失败：%v",
	DesktopLaunched:         "已启动 %s，稍后用 screenshot 确认窗口",
	DesktopRegionNotObject:  "参数 region 必须是 JSON 对象",
	DesktopRegionEmpty:      "参数 region 的 width 和 height 必须大于 0",
	DesktopScreenshotFailed: "截图失败：%v",
	DesktopScreenSize:       "屏幕 %dx%d 像素；click 等工具使用同一坐标。",
	DesktopReadShotFailed:   "读取截图失败：%w",
	DesktopRegionOutside:    "截图区域超出 %dx%d 像素的屏幕",
	DesktopEncodeFailed:     "编码局部截图失败：%w",
	DesktopRegionSize:       "屏幕 %dx%d 像素。截图区域 x=%d, y=%d, width=%d, height=%d。键鼠使用整屏坐标。",
	DesktopListFailed:       "列出窗口失败：%v",
}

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

	RecycleResumed:     "the sandbox resumed from sleep",
	RecycleLongRunning: "the Agent process has run for more than %s",
	RecycleAuthChanged: "the Agent's login or configuration files changed",
	RecycleMCPChanged:  "the MCP servers' tool lists changed",
	WatchdogLoop:       "the same tool call ran %d times in a row (%s)",
	WatchdogMaxTime:    "the turn ran longer than %s",
	WatchdogIdle:       "no output, CPU or disk activity for %s",
	WatchdogStuck:      "%w: %s; the Agent looked stuck, so the turn was stopped",
	WatchdogStopped:    "%w: %s; the turn was stopped",
	TurnTimedOut:       "The turn timed out and was stopped",
	StallContinue:      "The previous step was stopped after a stretch with no output, CPU or disk activity, and its foreground process has exited. Files already written to the workspace are still there. If you need a long-running service, put it in the background with setsid nohup <command> </dev/null >log 2>&1 &, then finish from where it stopped instead of starting over.",
	LoopContinue:       "The previous step was stopped because it kept repeating the same tool call with identical arguments. Files already written to the workspace are still there. Do not repeat that call: first work out why it did not do what you expected, take another approach, then finish from where it stopped.",

	BrowserUploadIntro:  "## Uploading files in the sandbox browser\nWhen a web page in the sandbox's headed Chromium needs a file upload, use chrome-devtools take_snapshot to find the page's file input or choose-file button. Make sure the sandbox file the user named exists and is readable, then pass its absolute path to upload_file. Chat attachments are listed in attached_files.\nSubmit through the page's controls or wait for the automatic upload, then check the file name and result on the page. When the result is unclear, read the page state before deciding whether to retry. Ask the user when the file is ambiguous, and explain what blocked you. To verify a system file picker, use the desktop mouse, keyboard and screenshots.",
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
	CodexLoginRepaste:         "The Codex login expired or cannot be refreshed. Sign in to ChatGPT again with a device code in the workspace credentials, or re-paste the login file (~/.codex/auth.json).",
	CodexConnectionAuthFailed: "Codex could not authenticate with the model connection; check the selected model's API key",
	CodexSteerNoReply:         "Could not confirm the steering message was delivered: Codex did not answer and the turn has not recorded this input",
	CodexExited:               "The Codex app-server exited.",
	CodexTurnFailed:           "This Codex turn failed",
	OpenCodeExited:            "OpenCode serve exited.",
	PiExited:                  "Pi exited.",
	PiRetryFailed:             "Pi's automatic retry failed",
	PiRequestFailed:           "Pi's model request failed",
	KimiMissingKey:            "Kimi Code needs a Coding Plan API key: set GRASP_KIMI_CODE_API_KEY in the workspace credentials",
	KimiSiteMismatch:          "The key must match the selected site: use a Coding Plan API key from kimi.com/code/console (China) or kimi.ai/code/console (international).",
	KimiModelUnavailable:      "The model is unavailable: make sure the model ID exists on the selected site and this account can use it.",
	KimiUnknownSite:           "Unknown Kimi Code service site",
	KimiCodingPlanOnly:        "Kimi Code uses only the Coding Plan and does not accept a custom model endpoint",

	DesktopInstructions:     "Grasp cloud desktop (desktop MCP).\n- When the user asks to use the desktop UI or to verify a system file picker, take a screenshot first to find the position, then act with move / click / type_text / key and verify the result.\n- For other tasks prefer the command line; list_apps shows each app's cli field. Apps with their own MCP (such as Blender) can be driven through its tools. Use this MCP when you need the mouse and keyboard.\n- Screenshots and mouse and keyboard use full-screen pixel coordinates. A partial screenshot states where it sits on the screen. While the user has taken over, mouse and keyboard tools return \"the user is in control\"; screenshots and window and app lists still work.",
	DesktopMissing:          "This image has no desktop (/etc/grasp-desktop is missing). Use a desktop image, or finish the task with the command line and the browser MCP.",
	DesktopUserControl:      "The user is in control of the desktop, so mouse and keyboard actions were refused. Try again later; screenshot and list tools still work.",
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
