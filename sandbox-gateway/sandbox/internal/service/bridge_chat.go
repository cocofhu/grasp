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
	"backend/internal/i18n"
	"backend/internal/provider"

	"github.com/cocofhu/grasp/link"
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
	if busy || b.BeginPlatformTurn != nil && !b.hasQueuedPrompt() {
		// Both an enqueue and the end of the active binding pump again.
		b.BroadcastQueueState()
		return
	}
	b.ensureSelectableModel()
	b.queueMu.Lock()
	compactHead := len(b.promptQueue) > 0 && b.promptQueue[0].CompactGeneration != 0
	b.queueMu.Unlock()
	b.recycleStaleAgent(compactHead)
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
	if compactHead && item.CompactGeneration == 0 {
		// Cancellation may have promoted a prompt while we checked the agent.
		// Recheck the platform binding before admitting that prompt.
		b.queueMu.Unlock()
		b.turnMu.Unlock()
		b.enqueueMu.Unlock()
		go b.pumpPromptQueue()
		return
	}
	b.promptQueue = b.promptQueue[1:]
	b.queueMu.Unlock()

	b.mu.Lock()
	p := b.sess
	ctx := b.agentCtx
	if b.BeginPlatformTurn != nil && item.CompactGeneration == 0 && link.IsTurnOperation(item.OpID) {
		b.platformGeneration = b.agentGeneration
	}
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
	turnCtx, cancelCause := context.WithCancelCause(ctx)
	cancelTurn := func() { cancelCause(context.Canceled) }
	compact := item.CompactGeneration != 0 || item.Action == UserChatCommand && strings.TrimSpace(item.Text) == "/compact"
	th := &promptTurn{compact: compact, cancel: cancelTurn, cancelCause: cancelCause, opID: oid, userText: item.Text, imageCount: userImageCount(item.Images), started: time.Now(), loopC: make(chan struct{}, 1)}
	th.lastActivity.Store(time.Now().UnixNano())
	b.activeTurn = th
	b.turnMu.Unlock()
	b.enqueueMu.Unlock()

	log.Printf("prompt %s oid=%s: starting session/prompt textLen=%d", b.AgentLogPrefix(), oid, len(item.Text))

	b.BroadcastQueueState()
	// 每轮 prompt 边界：避免上一轮未收到 prompt_done 时前端仍把新正文流式接到同一助手块（见 chat_view appendStreamAgent）
	promptBeginData := map[string]any{
		"type":      "prompt_begin",
		"sessionId": p.SessionID(),
		"opId":      oid,
		"text":      item.Text,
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

func (b *Bridge) continueAfterStall(p provider.Session, item queuedPrompt, th *promptTurn) (provider.TurnResult, error) {
	th.continued.Store(true)
	th.recover.Store(false)
	th.timedOut.Store(false)
	th.loop.reset()
	select {
	case <-th.loopC:
	default:
	}
	prompt := i18n.T(i18n.StallContinue)
	if th.loopRecover.Load() {
		prompt = i18n.T(i18n.LoopContinue)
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
		// The Server may already have acknowledged prompt_done. Keep the
		// turn reserved until its native resume pointer is on disk.
		if b.ReleaseDesktop != nil {
			b.ReleaseDesktop(b.ID())
		}
		b.rememberSession(p)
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
		b.pumpPromptQueue()
	}()
	if item.CompactGeneration != 0 {
		b.runCompact(turnCtx, p, item, oid)
		return
	}
	if b.BeginPlatformTurn != nil && link.IsTurnOperation(oid) {
		call, finish := b.BeginPlatformTurn(turnCtx, oid, p.Capabilities().TurnScopedTools)
		defer finish()
		if call != nil {
			turnCtx = provider.WithPlatformCall(turnCtx, call)
		}
	}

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
			log.Printf("prompt %s oid=%s: writing attachments to disk failed: %v", b.AgentLogPrefix(), oid, merr)
			b.Broadcast(map[string]any{"op": "error", "message": i18n.T(i18n.AttachmentSaveFail, merr.Error()), "opId": oid})
			b.Broadcast(eventEnvelope(map[string]any{
				"type":       "prompt_done",
				"sessionId":  p.SessionID(),
				"stopReason": "failed",
				"opId":       oid,
			}, oid))
			return
		}
		log.Printf("prompt %s oid=%s: wrote %d attachments to disk", b.AgentLogPrefix(), oid, len(files))
		text = provider.AppendAttachmentRefs(text, files)
		images = nil
	}

	b.mu.Lock()
	compactPreamble := b.compactPreamble
	b.mu.Unlock()
	if compactPreamble != "" {
		text = i18n.T(i18n.EarlierConversation) + compactPreamble + "\n\n" + i18n.T(i18n.CurrentUserMessage) + text
	}
	idle, max := b.turnLimits(item)
	stopWatch := b.watchTurn(p, th, idle, max)
	res, err := p.Prompt(turnCtx, text, images)
	stopWatch()
	b.mu.Lock()
	if b.sess == p {
		b.sessHistory = true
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
		log.Printf("prompt %s oid=%s: continuing once after the idle stop", b.AgentLogPrefix(), oid)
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
		log.Printf("prompt %s oid=%s: stopped on timeout stopReason=%q err=%v", b.AgentLogPrefix(), oid, stopReason, err)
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
			log.Printf("prompt %s oid=%s: turn ended stopReason=refusal (usually an auth failure: check CODEBUDDY_API_KEY and the region CODEBUDDY_INTERNET_ENVIRONMENT, or run codebuddy login)", b.AgentLogPrefix(), oid)
			b.Broadcast(map[string]any{
				"op":      "error",
				"opId":    oid,
				"message": i18n.T(i18n.CodeBuddyRefusal),
			})
		}
		return
	}
	log.Printf("prompt %s oid=%s: ended err=%v", b.AgentLogPrefix(), oid, err)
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
			log.Printf("ws→acp %s: telling the Agent to stop failed: %v", b.AgentLogPrefix(), err)
		}
	}
	if stopTurn != nil {
		stopTurn()
	}
	log.Printf("ws→acp %s: CancelPrompt done", b.AgentLogPrefix())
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
func (b *Bridge) CancelPromptOp(op Operation) string {
	op.OpID = strings.TrimSpace(op.OpID)
	if !b.controls(op) {
		return CancelAckUnknown
	}
	opID := op.OpID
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
				log.Printf("ws→acp %s oid=%s: telling the Agent to stop failed: %v", b.AgentLogPrefix(), opID, err)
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
		log.Printf("acp-bridge: the current model is unavailable and switching back to the primary model failed: %v", err)
		return
	}
	if sess != nil {
		b.Broadcast(b.ConnectedPayload(sess))
	}
}

func (b *Bridge) canQueuePrompt() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return sessionUsable(b.sess) || b.reviving
}

// ObservePrompt closes admission before a recovery snapshot is published.
// If ChatWithLimits won the race, preserve the accepted operation so the
// observer can follow its queue entry, running turn or completed events.
func (b *Bridge) ObservePrompt(op Operation) (bool, error) {
	b.enqueueMu.Lock()
	defer b.enqueueMu.Unlock()
	if !link.IsTurnOperation(op.OpID) {
		return false, ErrStaleExecution
	}
	if err := b.advanceExecution(op); err != nil {
		return false, err
	}
	opID := op.OpID
	if b.admittedOps == nil {
		b.admittedOps = make(map[string]bool)
	}
	if _, seen := b.admittedOps[opID]; !seen {
		b.admittedOps[opID] = false
	}
	return b.admittedOps[opID], nil
}

// ChatWithLimits queues a caller-identified operation. Positive limits
// override the configured total duration and idle timeout for this turn.
func (b *Bridge) ChatWithLimits(text string, op Operation, action string, images []PromptImage, maxDuration, idleTimeout time.Duration) error {
	op.OpID = strings.TrimSpace(op.OpID)
	opID := op.OpID
	t := strings.TrimSpace(text)
	if t == "" && len(images) == 0 {
		return errors.New("empty message")
	}
	if strings.TrimSpace(opID) == "" {
		return errors.New("missing chat operation ID")
	}
	return b.enqueue(op, queuedPrompt{Text: t, OpID: opID, Action: action, Images: images, MaxDuration: maxDuration, IdleTimeout: idleTimeout})
}

// Compact uses the same admission fence and replay log as a managed prompt.
// Ordinary text, including a literal slash command, never selects this path.
func (b *Bridge) Compact(op Operation, generation uint64) error {
	if generation == 0 || op.Epoch <= 0 || !link.IsTurnOperation(op.OpID) {
		return ErrStaleExecution
	}
	return b.enqueue(op, queuedPrompt{Text: "/compact", OpID: op.OpID, Action: "compact", CompactGeneration: generation})
}

func (b *Bridge) enqueue(op Operation, item queuedPrompt) error {
	opID := op.OpID
	b.enqueueMu.Lock()
	if err := b.advanceExecution(op); err != nil {
		b.enqueueMu.Unlock()
		return err
	}
	if !b.canQueuePrompt() {
		b.enqueueMu.Unlock()
		if err := b.retryPendingRebuild(); err != nil {
			return err
		}
		b.enqueueMu.Lock()
		if err := b.advanceExecution(op); err != nil {
			b.enqueueMu.Unlock()
			return err
		}
		if !b.canQueuePrompt() {
			b.enqueueMu.Unlock()
			return errors.New("not connected; send connect first")
		}
	}

	if accepted, ok := b.admittedOps[opID]; ok {
		b.enqueueMu.Unlock()
		if !accepted {
			return errors.New("chat operation was retired during recovery")
		}
		b.BroadcastQueueState()
		return nil
	}
	b.queueMu.Lock()
	if len(b.promptQueue) >= MaxPromptQueueItems {
		b.queueMu.Unlock()
		b.enqueueMu.Unlock()
		return fmt.Errorf(i18n.F(i18n.QueueFull), MaxPromptQueueItems)
	}
	if link.IsTurnOperation(opID) {
		if b.admittedOps == nil {
			b.admittedOps = make(map[string]bool)
		}
		b.admittedOps[opID] = true
	}
	b.promptQueue = append(b.promptQueue, item)
	b.queueMu.Unlock()
	b.enqueueMu.Unlock()
	// The pump owns turnMu for its single-worker reservation. Do not keep
	// enqueueMu while pumping: model fallback may reconnect under ensureMu.
	b.BroadcastQueueState()
	b.pumpPromptQueue()
	return nil
}
