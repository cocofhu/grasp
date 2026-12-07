package runtime

import (
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func TestSandboxResourcesText(t *testing.T) {
	if got := sandboxResourcesText(lang.ZH, 0); got != "" {
		t.Fatalf("no limit: got %q, want empty", got)
	}
	got := sandboxResourcesText(lang.ZH, 8192)
	for _, want := range []string{
		"## 沙箱资源",
		"8192 MiB",
		"串行执行",
		"--max-old-space-size` 不超过 3072",
		"--maxWorkers=2",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestPromptMemoryPrefersGatewayResolvedLimit(t *testing.T) {
	previous := sandbox.DefaultMemoryMB()
	t.Cleanup(func() { sandbox.SetDefaultMemoryMB(previous) })
	sandbox.SetDefaultMemoryMB(0)
	if got := promptMemoryMB(nil); got != 0 {
		t.Fatalf("no sandbox and no override: got %d", got)
	}
	if got := promptMemoryMB(&sandbox.Sandbox{MemoryMB: 3072}); got != 3072 {
		t.Fatalf("gateway-resolved limit ignored: got %d", got)
	}
	sandbox.SetDefaultMemoryMB(8192)
	if got := promptMemoryMB(&sandbox.Sandbox{}); got != 8192 {
		t.Fatalf("unreported limit must fall back to the override: got %d", got)
	}
	if got := promptMemoryMB(&sandbox.Sandbox{MemoryMB: 4096}); got != 4096 {
		t.Fatalf("actual sandbox limit must win: got %d", got)
	}
}

func TestTimeLimitsTextEnglishUnits(t *testing.T) {
	got := timeLimitsText(NodeReq{Language: lang.EN, Config: map[string]any{"timeout": 1}}, 90*time.Second)
	for _, want := range []string{"## Time limits", "- 1 minute in a row", "total time limit of 1 minute and"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	got = timeLimitsText(NodeReq{Language: lang.EN, Config: map[string]any{"timeout": 30}}, 15*time.Minute)
	for _, want := range []string{"- 15 minutes in a row", "total time limit of 30 minutes and"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}
