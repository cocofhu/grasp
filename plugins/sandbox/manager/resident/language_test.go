package resident

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/cocofhu/grasp/kernel/i18n"
	sandboxmsg "github.com/cocofhu/grasp/plugins/sandbox/messages"
)

func TestFailureTextRendersInTheRecordLanguage(t *testing.T) {
	const maxFailureText = 500
	err := i18n.NewError(sandboxmsg.StatusCleanupPending, i18n.Args{"Detail": errSandboxNotRunning("stopped")})
	if got, want := sandboxmsg.StoredFailureText(i18n.EN, err), "Cleaning up resources did not finish and will be retried: The sandbox container is not running (status: stopped)."; got != want {
		t.Fatalf("en = %q, want %q", got, want)
	}
	if got, want := sandboxmsg.StoredFailureText(i18n.ZH, err), "资源清理未完成，将自动重试：沙箱容器不在运行（状态：stopped）"; got != want {
		t.Fatalf("zh = %q, want %q", got, want)
	}
	if sandboxmsg.StoredFailureText(i18n.EN, nil) != "" {
		t.Fatal("no failure renders empty")
	}
	long := sandboxmsg.StoredFailureText(i18n.ZH, errors.New(strings.Repeat("长", maxFailureText)))
	if len(long) > maxFailureText || !utf8.ValidString(long) {
		t.Fatalf("cut %d bytes, valid=%v", len(long), utf8.ValidString(long))
	}
}
