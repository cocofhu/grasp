package handlers

import (
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
)

func TestSandboxProxyErrorHTML(t *testing.T) {
	zh := sandboxProxyErrorHTML(lang.ZH, "VNC", "10.0.0.2:6080", errors.New("dial <refused>"))
	for _, want := range []string{
		`<html lang="zh-CN">`,
		`<title>VNC 不可达</title>`,
		`<h1>VNC 通道不可达</h1>`,
		`<p>平台无法连接到沙箱上游 <code>10.0.0.2:6080</code>。</p>`,
		`<p class="muted">dial &lt;refused&gt;</p>`,
	} {
		if !strings.Contains(zh, want) {
			t.Errorf("zh page missing %q:\n%s", want, zh)
		}
	}
	en := sandboxProxyErrorHTML(lang.EN, `<b>`, `h:1`, nil)
	for _, want := range []string{
		`<html lang="en">`,
		`<title>&lt;b&gt; is unreachable</title>`,
		`<p>The platform cannot connect to the sandbox upstream <code>h:1</code>.</p>`,
		`<p class="muted">connection failed</p>`,
	} {
		if !strings.Contains(en, want) {
			t.Errorf("en page missing %q:\n%s", want, en)
		}
	}
}
