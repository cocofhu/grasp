package mcp

import (
	"errors"
	"fmt"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

var (
	_ = lang.ZH
	_ = fmt.Sprintf
	_ = errors.New
)

// The Chinese entries render exactly what the replaced format strings did.
func TestMigratedTextMatchesFormat_mcp_70(t *testing.T) {
	for _, c := range []struct{ site, old, got string }{
		{"preview.go:91", fmt.Sprintf("<工作目录>"), prompts.Text(lang.ZH, prompts.McpWorkdirPlaceholder, nil)},
		{"preview.go:94", fmt.Sprintf("<启动命令>"), prompts.Text(lang.ZH, prompts.McpCommandPlaceholder, nil)},
		{"preview.go:96", fmt.Sprintf("预览端口 %d 的服务(pid %d)还挂在 Agent 的终端里，本轮结束时会被一起关掉，平台不会替你重启。请结束它，用独立会话重新启动后再调用 set_preview：kill %d; (cd %s && setsid nohup %s </dev/null >/tmp/preview-%d.log 2>&1 &)", 7, 8, 8, "s3", "s4", 7), prompts.Text(lang.ZH, prompts.McpPreviewAttached, prompts.Args{"Port": 7, "PID": 8, "Dir": "s3", "Cmd": "s4"})},
		{"preview.go:155", fmt.Errorf("预览端口 %d 不可达：请确认服务已启动并监听 0.0.0.0:%d，然后重试 set_preview", 7, 7).Error(), prompts.NewError(prompts.McpPreviewUnreachable, prompts.Args{"Port": 7}).Error()},
		{"preview.go:159", fmt.Errorf("预览端口 %d 不可达：请确认服务已启动并监听 0.0.0.0:%d，然后重试 set_preview", 7, 7).Error(), prompts.NewError(prompts.McpPreviewUnreachable, prompts.Args{"Port": 7}).Error()},
		{"preview.go:162", fmt.Errorf("预览端口 %d 没有进程在监听：请先在沙箱里启动服务并监听 0.0.0.0:%d，然后重试 set_preview", 7, 7).Error(), prompts.NewError(prompts.McpPreviewNotListening, prompts.Args{"Port": 7}).Error()},
		{"preview.go:166", fmt.Errorf("预览端口 %d 只监听在 %s，平台访问不到：请改为监听 0.0.0.0:%d，然后重试 set_preview", 7, "s1", 7).Error(), prompts.NewError(prompts.McpPreviewLoopbackOnly, prompts.Args{"Port": 7, "Addresses": "s1"}).Error()},
		{"preview.go:169", fmt.Errorf("预览端口 %d 已在 %s 监听，但网关没有可用的端口映射：请使用沙箱已映射的端口后重试 set_preview", 7, "s1").Error(), prompts.NewError(prompts.McpPreviewNoMapping, prompts.Args{"Port": 7, "Addresses": "s1"}).Error()},
		{"preview.go:171", fmt.Errorf("预览端口 %d 已在 %s 监听，但平台请求没有响应（服务可能还在启动或卡住）：确认服务能正常返回后重试 set_preview", 7, "s1").Error(), prompts.NewError(prompts.McpPreviewNoResponse, prompts.Args{"Port": 7, "Addresses": "s1"}).Error()},
		{"preview.go:238", fmt.Errorf("端口 %d 是沙箱自带的服务（SSH、远程桌面、IDE、浏览器调试、沙箱后端或桌面内部服务 6090–6099），不能登记为预览；请登记你启动的前端页面端口", 7).Error(), prompts.NewError(prompts.McpPreviewReservedPort, prompts.Args{"Port": 7}).Error()},
		{"preview.go:446", fmt.Sprintf("ok: 预览已注册"), prompts.Text(lang.ZH, prompts.McpPreviewOk, nil)},
		{"preview.go:448", fmt.Sprintf(";审批人入口 %s", "s0"), prompts.Text(lang.ZH, prompts.McpPreviewPublicURL, prompts.Args{"URL": "s0"})},
		{"preview.go:450", fmt.Sprintf("(已注入取点脚本)"), prompts.Text(lang.ZH, prompts.McpPreviewPicked, nil)},
		{"preview.go:453", fmt.Sprintf(";沙箱桌面浏览器已切到 http://127.0.0.1:%d/(用户在远程桌面里看到的就是这一页,你自测也用这个地址)", 7), prompts.Text(lang.ZH, prompts.McpPreviewDesktop, prompts.Args{"Port": 7})},
		{"preview.go:454", fmt.Sprintf(";代理 URL: %s", "s0"), prompts.Text(lang.ZH, prompts.McpPreviewProxyURL, prompts.Args{"URL": "s0"})},
		{"preview.go:456", fmt.Sprintf(";注意:"), prompts.Text(lang.ZH, prompts.McpPreviewNote, nil)},
		{"preview.go:494", fmt.Errorf("无法探测预览端口:沙箱未就绪").Error(), prompts.NewError(prompts.McpPreviewSandboxNotReady, nil).Error()},
		{"preview.go:521", fmt.Errorf("预览端口 %d 没有进程在监听：请先在沙箱里启动服务，然后重试 set_preview", 7).Error(), prompts.NewError(prompts.McpPreviewNotListeningShort, prompts.Args{"Port": 7}).Error()},
		{"preview.go:561", fmt.Sprintf("$PREVIEW_PORT(=%d) 当前无法切换，端口 %d 的活动预览不会注入取点脚本；需要取点时请把服务开在 $PREVIEW_PORT", 7, 8), prompts.Text(lang.ZH, prompts.McpPreviewSwitchUnavailable, prompts.Args{"PreviewPort": 7, "Port": 8})},
		{"preview.go:563", fmt.Sprintf("沙箱的预览注入代理不支持切换端口（运行时较旧），端口 %d 的活动预览可能没有取点；需要取点请把服务开在 $PREVIEW_PORT", 7), prompts.Text(lang.ZH, prompts.McpPreviewSwitchUnsupported, prompts.Args{"Port": 7})},
		{"preview.go:586", fmt.Errorf("预览端口 %d 已接到 $PREVIEW_PORT(=%d)，但平台经 $PREVIEW_PORT 访问不到它：确认服务能正常返回 HTTP 后重试 set_preview", 7, 8).Error(), prompts.NewError(prompts.McpPreviewSwitchUnreachable, prompts.Args{"Port": 7, "PreviewPort": 8}).Error()},
		{"preview.go:644", fmt.Errorf("预览端口 %d 可以访问，但无法确认服务已脱离 Agent 终端独立运行：%w；可稍后重试 set_preview", 7, errors.New("w1")).Error(), prompts.NewError(prompts.McpPreviewDetachUnknown, prompts.Args{"Port": 7, "Err": errors.New("w1")}).Error()},
		{"preview.go:675", fmt.Sprintf("预览独立入口绑定失败，已降级为仅远程桌面预览"), prompts.Text(lang.ZH, prompts.McpPreviewBindDegraded, nil)},
	} {
		if c.old != c.got {
			t.Errorf("%s:\n old %q\n new %q", c.site, c.old, c.got)
		}
	}
}
