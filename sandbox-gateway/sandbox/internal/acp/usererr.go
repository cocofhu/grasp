package acp

import (
	"context"
	"errors"
	"strings"
	"syscall"

	"backend/internal/i18n"
)

// UserFacingAgentErr 将子进程 stdio 上的底层错误转成界面可读的说明（如 broken pipe）。
func UserFacingAgentErr(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	low := strings.ToLower(msg)
	if errors.Is(err, syscall.EPIPE) || strings.Contains(low, "broken pipe") || strings.Contains(msg, "write |1:") {
		return i18n.T(i18n.AgentPipeBroken)
	}
	if strings.Contains(low, "connection closed") {
		return i18n.T(i18n.AgentStdoutClosed)
	}
	return msg
}

// UserFacingAny 握手、session/prompt 等路径的统一错误文案（优先覆盖常见 I/O 与超时）。
func UserFacingAny(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return i18n.T(i18n.WaitTimedOut)
	}
	if errors.Is(err, context.Canceled) {
		return i18n.T(i18n.OperationCancelled)
	}
	msg := err.Error()
	if hint := UserFacingAgentErr(err); hint != msg {
		return hint
	}
	return msg
}
