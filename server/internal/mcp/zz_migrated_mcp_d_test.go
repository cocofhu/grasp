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
		{"history.go:170", fmt.Sprintf("- #%d [门禁 %s「%s」→ 审阶段 %s] 人工意见: action=%s", 7, "s1", "s2", "s3", "s4"), prompts.Text(lang.ZH, prompts.McpGateLine, prompts.Args{"N": 7, "Gate": "s1", "Title": "s2", "Reviewed": "s3", "Action": "s4"})},
		{"history.go:175", fmt.Sprintf("  (细节: get_history_detail node_id=%s iteration=%d)", "s0", 8), prompts.Text(lang.ZH, prompts.McpDetailHint, prompts.Args{"Node": "s0", "N": 8})},
		{"history.go:179", fmt.Sprintf("- #%d [节点 %s「%s」] %s", 7, "s1", "s2", "s3"), prompts.Text(lang.ZH, prompts.McpNodeLine, prompts.Args{"N": 7, "Node": "s1", "Label": "s2", "Status": "s3"})},
		{"history.go:181", fmt.Sprintf(" · 错误: %s", "s0"), prompts.Text(lang.ZH, prompts.McpLineError, prompts.Args{"Error": "s0"})},
		{"history.go:191", fmt.Sprintf("(暂无相关历史)"), prompts.Text(lang.ZH, prompts.McpEmpty, nil)},
		{"history.go:193", fmt.Sprintf("当前阶段相关"), prompts.Text(lang.ZH, prompts.McpScopeStage, nil)},
		{"history.go:195", fmt.Sprintf("全部"), prompts.Text(lang.ZH, prompts.McpScopeAll, nil)},
		{"history.go:197", fmt.Sprintf("运行历史(%s,共 %d 条;历次人工反馈务必遵守,不要回退已确认的意见):\n", "s0", 8), prompts.Text(lang.ZH, prompts.McpHeader, prompts.Args{"Scope": "s0", "Count": 8})},
		{"history.go:218", fmt.Sprintf("- [门禁 %s「%s」] 人改产物: %s", "s0", "s1", "s2"), prompts.Text(lang.ZH, prompts.McpArtifactEditLine, prompts.Args{"Gate": "s0", "Title": "s1", "Detail": "s2"})},
		{"history.go:228", fmt.Sprintf("- [回退 %s「%s」→ %s「%s」] %s", "s0", "s1", "s2", "s3", "s4"), prompts.Text(lang.ZH, prompts.McpRollbackLine, prompts.Args{"From": "s0", "FromLabel": "s1", "To": "s2", "ToLabel": "s3", "Detail": "s4"})},
		{"history.go:268", fmt.Sprintf("- …省略第 %d–%d 条,用 read_artifact 或 get_history_detail 逐条查看", 7, 8), prompts.Text(lang.ZH, prompts.McpFolded, prompts.Args{"First": 7, "Last": 8})},
		{"history.go:304", "未找到该节点的执行记录", prompts.NewError(prompts.McpDetailNotFound, nil).Error()},
		{"history.go:309", fmt.Sprintf("门禁 %s「%s」· 审阶段 %s · 第%d次\n", "s0", "s1", "s2", 10), prompts.Text(lang.ZH, prompts.McpDetailGate, prompts.Args{"Gate": "s0", "Title": "s1", "Reviewed": "s2", "N": 10})},
		{"history.go:313", fmt.Sprintf("人工决定: %s\n", "s0"), prompts.Text(lang.ZH, prompts.McpDetailAction, prompts.Args{"Action": "s0"})},
		{"history.go:315", fmt.Sprintf("人工填写: %s\n", "s0"), prompts.Text(lang.ZH, prompts.McpDetailComment, prompts.Args{"Comment": "s0"})},
		{"history.go:318", fmt.Sprintf("节点 %s「%s」· 第%d次 · 状态 %s\n", "s0", "s1", 9, "s3"), prompts.Text(lang.ZH, prompts.McpDetailNode, prompts.Args{"Node": "s0", "Label": "s1", "N": 9, "Status": "s3"})},
		{"history.go:322", fmt.Sprintf("错误: %s\n", "s0"), prompts.Text(lang.ZH, prompts.McpDetailError, prompts.Args{"Error": "s0"})},
		{"history.go:325", fmt.Sprintf("\n输出摘要:\n%s\n", "s0"), prompts.Text(lang.ZH, prompts.McpDetailOutput, prompts.Args{"Output": "s0"})},
		{"history.go:328", fmt.Sprintf("\n关键输出: %s\n", "s0"), prompts.Text(lang.ZH, prompts.McpDetailOutputs, prompts.Args{"Outputs": "s0"})},
		{"history.go:331", fmt.Sprintf("变量快照: %s\n", "s0"), prompts.Text(lang.ZH, prompts.McpDetailVars, prompts.Args{"Vars": "s0"})},
		{"history.go:334", fmt.Sprintf("\n事件日志:\n"), prompts.Text(lang.ZH, prompts.McpDetailEvents, nil)},
		{"history.go:358", fmt.Sprintf("…(共%d字)", 7), prompts.Text(lang.ZH, prompts.McpTruncated, prompts.Args{"Runes": 7})},
	} {
		if c.old != c.got {
			t.Errorf("%s:\n old %q\n new %q", c.site, c.old, c.got)
		}
	}
}
