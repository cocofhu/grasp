// 有界 FIFO + 单 worker 串行处理（promptQueue + pumpPromptQueue）。
package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"syscall"
	"time"

	"backend/internal/acp"
	"backend/internal/correl"
	"backend/internal/provider"

	zlog "github.com/rs/zerolog/log"
)

func (b *Bridge) clearPromptQueue() {
	b.queueMu.Lock()
	b.promptQueue = nil
	b.queueMu.Unlock()
}

// eventEnvelope 构造 op:event 帧；opId 挂在信封上（与 provider 无关），让客户端把帧归属到具体回合。
func eventEnvelope(data any, opID string) map[string]any {
	m := map[string]any{"op": "event", "data": data}
	if opID != "" {
		m["opId"] = opID
	}
	return m
}

func (b *Bridge) BroadcastQueueState() {
	m := b.queueSnapshot()
	m["op"] = "queue_state"
	b.Broadcast(m)
}

// pumpPromptQueue 在「当前无 activeTurn」时从 FIFO 取一条并启动执行。
// 须在启动 goroutine **之前**同步占用 activeTurn，否则连续 Chat 会在首条 runPrompt 尚未设 activeTurn 时再次入泵，导致多条 session/prompt 并发（顺序错乱）；须保证每会话单 worker 串行消费。
func (b *Bridge) pumpPromptQueue() {
	b.turnMu.Lock()
	busy := b.activeTurn != nil
	b.turnMu.Unlock()
	if !busy {
		b.ensureSelectableModel()
		b.recycleStaleAgent()
	}
	// Model fallback may reconnect under ensureMu, so take enqueueMu only
	// after it finishes. Keep the queue pop / restore / turn reservation
	// atomic with Connect and watcher cleanup.
	b.steerMu.Lock()
	defer b.steerMu.Unlock()
	b.enqueueMu.Lock()
	b.turnMu.Lock()
	if b.activeTurn != nil || b.recycling {
		b.turnMu.Unlock()
		b.enqueueMu.Unlock()
		b.BroadcastQueueState()
		return
	}

	b.queueMu.Lock()
	if len(b.promptQueue) == 0 {
		b.queueMu.Unlock()
		b.turnMu.Unlock()
		b.enqueueMu.Unlock()
		b.BroadcastQueueState()
		return
	}
	item := b.promptQueue[0]
	b.promptQueue = b.promptQueue[1:]
	b.queueMu.Unlock()

	b.mu.Lock()
	p := b.sess
	ctx := b.agentCtx
	b.mu.Unlock()
	if !sessionUsable(p) {
		b.queueMu.Lock()
		b.promptQueue = append([]queuedPrompt{item}, b.promptQueue...)
		b.queueMu.Unlock()
		b.turnMu.Unlock()
		b.enqueueMu.Unlock()
		b.BroadcastQueueState()
		return
	}

	oid := item.OpID
	if oid == "" {
		oid = correl.ID()
	}
	turnCtx, cancelCause := context.WithCancelCause(ctx)
	cancelTurn := func() { cancelCause(context.Canceled) }
	th := &promptTurn{cancel: cancelTurn, cancelCause: cancelCause, opID: oid, userText: item.Text, imageCount: userImageCount(item.Images), started: time.Now(), loopC: make(chan struct{}, 1)}
	th.lastActivity.Store(time.Now().UnixNano())
	b.activeTurn = th
	b.turnMu.Unlock()
	b.enqueueMu.Unlock()

	zlog.Info().Str("event", "agent.prompt_begin").Str("oid", oid).
		Str("sid", p.SessionID()).Int("text_len", len(item.Text)).Msg("开始 session/prompt")

	b.BroadcastQueueState()
	// 每轮 prompt 边界：避免上一轮未收到 prompt_done 时前端仍把新正文流式接到同一助手块（见 chat_view appendStreamAgent）
	promptBeginData := map[string]any{
		"type":       "prompt_begin",
		"sessionId":  p.SessionID(),
		"opId":       oid,
		"text":       item.Text,
		"promptText": item.Text,
	}
	addAttachmentPreview(promptBeginData, item.Images)
	b.Broadcast(eventEnvelope(promptBeginData, oid))

	go b.executePrompt(p, turnCtx, item, th, cancelTurn)
}

// addAttachmentPreview 让前端重放用户气泡：图片转 data URL，非图片只记文件名
// （附件已统一落盘，不嵌入 prompt）。
func addAttachmentPreview(data map[string]any, images []PromptImage) {
	var urls, fileNames []string
	for _, img := range images {
		if img.Data == "" || img.History {
			continue
		}
		mime := img.MimeType
		if mime == "" {
			mime = "application/octet-stream"
		}
		if strings.HasPrefix(strings.ToLower(mime), "image/") {
			urls = append(urls, "data:"+mime+";base64,"+img.Data)
			continue
		}
		name := strings.TrimSpace(img.Name)
		if name == "" {
			name = "attachment" + provider.ExtForMIME(mime)
		}
		fileNames = append(fileNames, name)
	}
	if len(urls) > 0 {
		data["imageURLs"] = urls
	}
	if len(fileNames) > 0 {
		data["fileNames"] = fileNames
	}
}

// stallContinuePrompt / loopContinuePrompt are shown only to the agent. The
// user does not see them.
const (
	stallContinuePrompt = "上一段因为连续没有任何输出、CPU 或磁盘活动已被终止，前台进程已经退出。工作区里已经写好的文件都还在。如果需要常驻服务，请用 setsid nohup <命令> </dev/null >日志 2>&1 & 放到后台，再从中断的地方接着做完，不要从头开始。"
	loopContinuePrompt  = "上一段在反复执行同一个工具调用（参数完全相同），已被终止。工作区里已经写好的文件都还在。不要再重复这个调用：先看清它为什么没有达到预期，换一种做法，再从中断的地方接着做完。"
)

// soloChatAction marks a normal Solo message from the platform. Skills and
// workflow prompts use the plain chat action.
const soloChatAction = "solo_chat"

const soloBrowserUploadIntro = `## 沙箱浏览器网页上传
在沙箱的有头 Chromium 中操作网页上传时,用 chrome-devtools 的 take_snapshot 定位目标页的文件框或选择文件按钮。确认用户指定的沙箱文件存在且可读,再把其绝对路径交给 upload_file。聊天附件路径见 attached_files。
通过页面控件完成提交或等待自动上传,核实页面上的文件名与结果。结果未知时先读取页面状态再决定是否重试。文件不明确时询问用户,受阻时说明原因。验证系统文件选择器时用桌面键鼠和截图。`

func (b *Bridge) continueAfterStall(p provider.Session, item queuedPrompt, th *promptTurn) (provider.TurnResult, error) {
	th.continued.Store(true)
	th.recover.Store(false)
	th.timedOut.Store(false)
	th.loop.reset()
	select {
	case <-th.loopC:
	default:
	}
	prompt := stallContinuePrompt
	if th.loopRecover.Load() {
		prompt = loopContinuePrompt
	}
	b.Broadcast(eventEnvelope(map[string]any{
		"type":      "turn_segment",
		"sessionId": p.SessionID(),
		"opId":      th.opID,
	}, th.opID))

	b.mu.Lock()
	parent := b.agentCtx
	b.mu.Unlock()
	if parent == nil {
		parent = context.Background()
	}
	turnCtx, cancelCause := context.WithCancelCause(parent)
	cancelTurn := func() { cancelCause(context.Canceled) }
	b.turnMu.Lock()
	th.cancel = cancelTurn
	th.cancelCause = cancelCause
	b.turnMu.Unlock()
	th.lastActivity.Store(time.Now().UnixNano())

	idle, max := b.turnLimits(item)
	stopWatch := b.watchTurn(p, th, idle, max)
	res, err := p.Prompt(turnCtx, prompt, nil)
	stopWatch()
	return res, err
}

func (b *Bridge) executePrompt(p provider.Session, turnCtx context.Context, item queuedPrompt, th *promptTurn, _ context.CancelFunc) {
	oid := th.opID
	defer func() {
		b.turnMu.Lock()
		if b.activeTurn == th {
			b.activeTurn = nil
		}
		stop := th.cancel
		b.turnMu.Unlock()
		if stop != nil {
			stop()
		}
		b.recordUserTurnDone(item)
		b.rememberSession(p)
		b.pumpPromptQueue()
	}()

	// 统一附件策略：图片/文件一律落盘到 /tmp/sbx-attach，prompt 里只引用绝对路径。
	// 这样 cursor / gemini / ACP 等都走同一套「读本地文件」能力，不再依赖各 CLI 的原生 image block。
	// 附件不随本轮删除：后续追问和切换模型后仍需按同一路径读取。
	text := item.Text
	images := item.Images
	if item.Action == UserChatCommand {
		var handled bool
		text, handled = b.executeChatCommand(turnCtx, p, item, oid)
		if handled {
			return
		}
	}
	if len(images) > 0 {
		files, merr := provider.MaterializeAttachments(images)
		if merr != nil {
			log.Printf("prompt %s oid=%s: 附件落盘失败: %v", b.AgentLogPrefix(), oid, merr)
			b.Broadcast(map[string]any{"op": "error", "message": "附件保存失败: " + merr.Error(), "opId": oid})
			b.Broadcast(eventEnvelope(map[string]any{
				"type":       "prompt_done",
				"sessionId":  p.SessionID(),
				"stopReason": "failed",
				"opId":       oid,
			}, oid))
			return
		}
		log.Printf("prompt %s oid=%s: 已将 %d 个附件落盘", b.AgentLogPrefix(), oid, len(files))
		text = provider.AppendAttachmentRefs(text, files)
		images = nil
	}

	b.mu.Lock()
	introduceBrowserUpload := item.Action == soloChatAction && b.sess == p && b.browserUploadPending
	compactPreamble := b.compactPreamble
	b.mu.Unlock()
	var promptContext string
	if introduceBrowserUpload {
		promptContext = soloBrowserUploadIntro + "\n\n"
	}
	if compactPreamble != "" {
		promptContext += "此前对话（节选）：\n" + compactPreamble + "\n\n"
	}
	if promptContext != "" {
		text = promptContext + "本轮用户消息：\n" + text
	}
	idle, max := b.turnLimits(item)
	stopWatch := b.watchTurn(p, th, idle, max)
	res, err := p.Prompt(turnCtx, text, images)
	stopWatch()
	b.mu.Lock()
	if b.sess == p {
		b.sessHistory = true
		if introduceBrowserUpload && err == nil {
			b.browserUploadPending = false
		}
	}
	b.mu.Unlock()
	if err == nil && res.StopReason == "end_turn" {
		b.mu.Lock()
		b.compactPreamble = ""
		b.mu.Unlock()
	}
	stopReason := res.StopReason
	// 已经正常收尾（只是子进程没退出）就不续跑，也不要杀掉预览服务。
	if finishedBeforeExit(stopReason, err) {
		return
	}
	if th.recover.Load() {
		log.Printf("prompt %s oid=%s: 空闲后续跑一次", b.AgentLogPrefix(), oid)
		b.turnMu.Lock()
		th.carriedUsage = res.Usage
		th.carriedPartial = res.UsagePartial
		b.turnMu.Unlock()
		res, err = b.continueAfterStall(p, item, th)
		stopReason = res.StopReason
		if finishedBeforeExit(stopReason, err) {
			return
		}
	}
	if th.timedOut.Load() {
		log.Printf("prompt %s oid=%s: 超时终止 stopReason=%q err=%v", b.AgentLogPrefix(), oid, stopReason, err)
		if finishedBeforeExit(stopReason, err) {
			return
		}
		if stopReason == "" {
			// Transport returned without emitting prompt_done (e.g. ACP Call):
			// explain first — clients stop reading at prompt_done.
			text := th.lastCause
			if text == "" {
				text = timeoutCauseText(turnCtx)
			}
			b.Broadcast(eventEnvelope(map[string]any{"op": "raw", "type": "error_text", "text": text, "opId": oid}, oid))
			b.Broadcast(eventEnvelope(map[string]any{
				"type":         "prompt_done",
				"sessionId":    p.SessionID(),
				"stopReason":   provider.TimeoutStopReason(th.lastErr),
				"usage":        res.Usage,
				"usagePartial": res.UsagePartial,
				"opId":         oid,
			}, oid))
		}
		return
	}
	if err == nil {
		if sr := strings.ToLower(strings.TrimSpace(stopReason)); sr == "refusal" {
			log.Printf("prompt %s oid=%s: 轮次结束 stopReason=refusal（多为鉴权失败：检查 CODEBUDDY_API_KEY / 区域 CODEBUDDY_INTERNET_ENVIRONMENT，或执行 codebuddy login）", b.AgentLogPrefix(), oid)
			b.Broadcast(map[string]any{
				"op":   "error",
				"opId": oid,
				"message": "Agent 拒绝本轮请求（refusal）。CodeBuddy 多为 API Key 无效或区域不匹配：" +
					"请确认 CODEBUDDY_API_KEY（iOA 站：https://tencent.sso.copilot.tencent.com/profile/keys），" +
					"并设置 CODEBUDDY_INTERNET_ENVIRONMENT=ioa；也可 unset CODEBUDDY_API_KEY 后执行 codebuddy login。",
			})
		}
		return
	}
	log.Printf("prompt %s oid=%s: 结束 err=%v", b.AgentLogPrefix(), oid, err)
	if errors.Is(err, context.Canceled) {
		// Session already emitted prompt_done (e.g. oneshot); only synthesize
		// for transports that return cancel without a stop reason (ACP Call).
		if stopReason == "" && th.fromUserStop.Load() {
			b.Broadcast(eventEnvelope(map[string]any{
				"type":         "prompt_done",
				"sessionId":    p.SessionID(),
				"stopReason":   "cancelled",
				"usage":        res.Usage,
				"usagePartial": res.UsagePartial,
				"opId":         oid,
			}, oid))
		}
		return
	}
	if stopReason == "" && len(res.Usage) > 0 {
		b.Broadcast(eventEnvelope(map[string]any{"type": "error_text", "text": err.Error()}, oid))
		b.Broadcast(eventEnvelope(map[string]any{"type": "prompt_done", "stopReason": "failed", "usage": res.Usage, "usagePartial": res.UsagePartial}, oid))
	}
	low := strings.ToLower(err.Error())
	if strings.Contains(low, "connection closed") || strings.Contains(low, "broken pipe") ||
		strings.Contains(low, "write |1:") || errors.Is(err, syscall.EPIPE) {
		// Pipe death usually means the agent process exited; surface to the UI
		// so the client is not left waiting on an open turn.
		b.Broadcast(map[string]any{"op": "error", "message": acp.UserFacingAny(err), "opId": oid})
		return
	}
	b.Broadcast(map[string]any{"op": "error", "message": acp.UserFacingAny(err), "opId": oid})
}

func (b *Bridge) CancelPrompt() {
	b.mu.Lock()
	p := b.sess
	b.mu.Unlock()

	var stopTurn context.CancelFunc
	b.turnMu.Lock()
	if t := b.activeTurn; t != nil {
		t.fromUserStop.Store(true)
		stopTurn = t.cancel
	}
	b.turnMu.Unlock()

	// 先通知 Agent（session/cancel + $/cancel_request），再取消本地 wait，避免只断客户端、子进程仍在跑
	if p != nil {
		if err := p.Cancel(); err != nil {
			log.Printf("ws→acp %s: Stop 通知 Agent 失败: %v", b.AgentLogPrefix(), err)
		}
	}
	if stopTurn != nil {
		stopTurn()
	}
	log.Printf("ws→acp %s: CancelPrompt 已执行", b.AgentLogPrefix())
	// 取消当前轮次并丢弃尚未开始处理的排队消息
	b.clearPromptQueue()
	b.BroadcastQueueState()
}

// Cancel ack statuses carried by op:cancel_ack.
const (
	CancelAckCancelling = "cancelling" // 正在执行的回合已发出取消，终态以该 opId 的 prompt_done 为准
	CancelAckRemoved    = "removed"    // 尚未开始的排队项已移除，不会再有 prompt_done
	CancelAckUnknown    = "unknown"    // 既不在执行也不在排队（多为已结束）
)

// CancelPromptOp 只取消 opID 对应的回合：正在执行的就取消它（不清空后续队列），排队中的就只移除这一条。
// opID 为空时等同 CancelPrompt（取消当前回合并清空队列）。每次都会广播 op:cancel_ack 作为回执。
func (b *Bridge) CancelPromptOp(opID string) string {
	opID = strings.TrimSpace(opID)
	if opID == "" {
		b.CancelPrompt()
		return CancelAckCancelling
	}
	status := CancelAckUnknown
	var stopTurn context.CancelFunc
	b.turnMu.Lock()
	if t := b.activeTurn; t != nil && t.opID == opID {
		t.fromUserStop.Store(true)
		stopTurn = t.cancel
		status = CancelAckCancelling
	}
	b.turnMu.Unlock()

	if stopTurn != nil {
		b.mu.Lock()
		p := b.sess
		b.mu.Unlock()
		if p != nil {
			if err := p.Cancel(); err != nil {
				log.Printf("ws→acp %s oid=%s: Stop 通知 Agent 失败: %v", b.AgentLogPrefix(), opID, err)
			}
		}
		stopTurn()
	} else if b.removeQueuedPrompt(opID) {
		status = CancelAckRemoved
	}
	log.Printf("ws→acp %s oid=%s: CancelPromptOp status=%s", b.AgentLogPrefix(), opID, status)
	b.Broadcast(map[string]any{"op": "cancel_ack", "opId": opID, "status": status})
	b.BroadcastQueueState()
	return status
}

func (b *Bridge) removeQueuedPrompt(opID string) bool {
	b.queueMu.Lock()
	defer b.queueMu.Unlock()
	for i, q := range b.promptQueue {
		if q.OpID == opID {
			b.promptQueue = append(b.promptQueue[:i:i], b.promptQueue[i+1:]...)
			return true
		}
	}
	return false
}

// ensureSelectableModel returns the chat to the primary model before the next
// prompt when the explicit selection is outside the configured set or no longer
// available. An empty selection already follows the primary model.
func (b *Bridge) ensureSelectableModel() {
	id := b.Model()
	if ModelSelectable(id) {
		return
	}
	effort := b.ReasoningEffort()
	primary := ""
	if b.mgr != nil {
		primary = b.mgr.DefaultModel()
	}
	if !ReasoningEffortSelectable(primary, effort) {
		effort = ""
	}
	sess, _, err := b.SwitchModelSettings("", effort, nil)
	if err != nil {
		log.Printf("acp-bridge: 当前模型已不可用，回到主模型失败: %v", err)
		return
	}
	if sess != nil {
		b.Broadcast(b.ConnectedPayload(sess))
	}
}

// ChatWithLimits 与 WebSocket 单次 chat 帧共用 oid（与 InMessage.ID 一致）；action 默认 chat，
// 无 oid 时自动生成。maxDuration>0 时限制本回合总时长，idleTimeout>0 时覆盖本回合的无动作时限。
func (b *Bridge) ChatWithLimits(text, opID, action string, images []PromptImage, maxDuration, idleTimeout time.Duration) error {
	t := strings.TrimSpace(text)
	if t == "" && len(images) == 0 {
		return errors.New("empty message")
	}
	if opID == "" {
		opID = correl.ID()
	}
	action = strings.TrimSpace(action)
	if action == "" {
		action = "chat"
	}
	b.enqueueMu.Lock()

	b.mu.Lock()
	ok := sessionUsable(b.sess) || b.reviving
	b.mu.Unlock()
	if !ok {
		b.enqueueMu.Unlock()
		return errors.New("not connected; send connect first")
	}

	b.queueMu.Lock()
	if len(b.promptQueue) >= MaxPromptQueueItems {
		b.queueMu.Unlock()
		b.enqueueMu.Unlock()
		return fmt.Errorf("消息队列已满（最多 %d 条），请等待当前回复结束后再发", MaxPromptQueueItems)
	}
	b.promptQueue = append(b.promptQueue, queuedPrompt{Text: t, OpID: opID, Action: action, Images: images, MaxDuration: maxDuration, IdleTimeout: idleTimeout})
	b.queueMu.Unlock()
	b.enqueueMu.Unlock()
	// The pump owns turnMu for its single-worker reservation. Do not keep
	// enqueueMu while pumping: model fallback may reconnect under ensureMu.
	b.BroadcastQueueState()
	b.pumpPromptQueue()
	return nil
}
