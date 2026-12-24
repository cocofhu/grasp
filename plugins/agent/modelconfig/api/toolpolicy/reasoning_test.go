package toolpolicy

import (
	"reflect"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

func TestReasoningEffortsRespectAdapterAndExactMetadata(t *testing.T) {
	no := false
	connection := &modelrouting.Connection{Models: []modelrouting.Model{
		{ID: "kimi", ReasoningEfforts: []string{" quiet ", "deep", "deep", ""}},
		{ID: "gpt-6.2-sol"},
		{ID: "gpt-6.2-astra"},
		{ID: "gpt-6.1-terra"},
		{ID: "gpt-6.1-sol"},
		{ID: "gpt-6-luna", Capabilities: modelrouting.ModelCapabilities{Reasoning: &no}, ReasoningEfforts: []string{"high"}},
	}}
	for _, tc := range []struct {
		backend, id string
		connection  *modelrouting.Connection
		want        []string
	}{
		{"deepseek_harness", "kimi", connection, []string{"quiet", "deep"}},
		{"codex", "kimi", connection, []string{"quiet", "deep"}},
		{"codex", "gpt-6.3-astra", nil, []string{"low", "medium", "high", "xhigh", "max", "ultra"}},
		{"codex", "gpt-6.2-sol", nil, []string{"low", "medium", "high", "xhigh", "max", "ultra"}},
		{"codex", "gpt-6.2-astra", nil, []string{"low", "medium", "high", "xhigh", "max", "ultra"}},
		{"codex", "gpt-6.1-terra", nil, []string{"low", "medium", "high", "xhigh", "max", "ultra"}},
		{"codex", "gpt-6.2-sol", connection, []string{"low", "medium", "high", "xhigh", "max", "ultra"}},
		{"codex", "gpt-6.2-astra", connection, []string{"low", "medium", "high", "xhigh", "max", "ultra"}},
		{"codex", "gpt-6.1-terra", connection, []string{"low", "medium", "high", "xhigh", "max", "ultra"}},
		{"codex", "gpt-6.1-sol", connection, []string{"low", "medium", "high", "xhigh", "max", "ultra"}},
		{"codex", "gpt-6-luna", nil, []string{"low", "medium", "high", "xhigh", "max"}},
		{"codex", "gpt-6-luna", connection, nil},
		{"codex", "gpt-6-astra", connection, nil},
		{"deepseek_harness", "gpt-6.1-sol", connection, nil},
		{"cursor", "kimi", connection, nil},
		{"opencode", "kimi", connection, nil},
		{"opencode", "kimi", &modelrouting.Connection{ProviderID: "tokenhub", Models: connection.Models}, nil},
		{"opencode", "kimi-k3.1-pro", &modelrouting.Connection{ProviderID: "tokenhub"}, []string{"low", "high", "max"}},
		{"opencode", "kimi-k3.1-pro", &modelrouting.Connection{ProviderID: "moonshot", BaseURL: "https://api.moonshot.cn/v1"}, []string{"low", "high", "max"}},
		{"opencode", "deepseek-v4.1-flash", &modelrouting.Connection{ProviderID: "tokenhub"}, []string{"low", "high", "max"}},
		{"opencode", "DeepSeek-V4.1-Flash-1017", &modelrouting.Connection{ProviderID: "tokenhub"}, []string{"low", "high", "max"}},
		{"opencode", "deepseek/deepseek-flash", &modelrouting.Connection{BaseURL: "https://tokenhub-intl.tencentcloudmaas.com/v1"}, []string{"low", "high", "max"}},
		{"opencode", "vendor/deepseek-v4.1-flash", &modelrouting.Connection{ProviderID: "hunyuan"}, []string{"low", "high", "max"}},
		{"opencode", "deepseek-flash", &modelrouting.Connection{ProviderID: "deepseek", BaseURL: "https://api.deepseek.com"}, []string{"low", "high", "max"}},
		{"opencode", "glm-5.3", &modelrouting.Connection{ProviderID: "zhipu", BaseURL: "https://open.bigmodel.cn/api/paas/v4"}, []string{"low", "high", "max"}},
		{"opencode", "qwen3.8-flash", &modelrouting.Connection{ProviderID: "qwen", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1"}, []string{"low", "medium", "xhigh"}},
		{"opencode", "qwen3.8-omni-flash", &modelrouting.Connection{BaseURL: "https://ap-southeast-1.maas.qwencloudapi.com/v1"}, []string{"low", "medium", "xhigh"}},
		{"opencode", "kimi/kimi-k3", &modelrouting.Connection{ProviderID: "qwen"}, []string{"max"}},
		{"opencode", "kimi-k3", &modelrouting.Connection{ProviderID: "qwen"}, []string{"low", "high", "max"}},
		{"opencode", "deepseek-v4-pro-0813", &modelrouting.Connection{ProviderID: "qwen"}, []string{"low", "high", "max"}},
		{"opencode", "gemini-3.1-flash-lite", &modelrouting.Connection{ProviderID: "google"}, []string{"minimal", "low", "medium", "high"}},
		{"opencode", "gemini-3.1-flash-lite-image", &modelrouting.Connection{ProviderID: "google"}, []string{"minimal", "high"}},
		{"opencode", "gemini-robotics-er-2-preview", &modelrouting.Connection{ProviderID: "google"}, []string{"minimal", "low", "medium", "high"}},
		{"opencode", "deepseek-v4-pro-260425", &modelrouting.Connection{ProviderID: "doubao"}, []string{"minimal", "low", "high", "max"}},
		{"opencode", "MiniMax-M3.1-Flash", &modelrouting.Connection{ProviderID: "minimax", BaseURL: "https://api.minimax.cn/v1"}, []string{"low", "medium", "high", "xhigh", "max"}},
		{"opencode", "MiniMax-M3", &modelrouting.Connection{ProviderID: "minimax"}, nil},
		{"opencode", "glm-5.3", &modelrouting.Connection{ProviderID: "openrouter", BaseURL: "https://openrouter.ai/api/v1"}, nil},
		{"opencode", "claude-opus-4-5", &modelrouting.Connection{ProviderID: "anthropic", BaseURL: "https://api.anthropic.com"}, nil},
		{"opencode", "deepseek-v4-flash", &modelrouting.Connection{ProviderID: "tokenhub", BaseURL: "https://tokenhub.tencentmaas.com/v1"}, []string{"low", "high", "max"}},
		{"opencode", "deepseek-v4-pro", &modelrouting.Connection{BaseURL: "https://tokenhub.tencentmaas.com/v1"}, []string{"low", "high", "max"}},
		{"opencode", "deepseek-v4-pro", &modelrouting.Connection{BaseURL: "https://tokenhub.tencentmaas.com.evil.example/v1"}, nil},
		{"opencode", "deepseek-v4-pro", &modelrouting.Connection{ProviderID: "tokenhub"}, []string{"low", "high", "max"}},
		{"opencode", "deepseek-v4-pro", nil, []string{"high", "max"}},
		{"opencode", "opencode/gpt-5.5", nil, []string{"none", "low", "medium", "high", "xhigh"}},
		{"opencode", "opencode/gpt-5.6-sol", nil, []string{"none", "low", "medium", "high", "xhigh", "max"}},
		{"opencode", "opencode/gpt-5.5-pro", nil, []string{"medium", "high", "xhigh"}},
		{"opencode", "opencode/claude-haiku-4-5", nil, []string{"high", "max"}},
		{"opencode", "opencode/claude-haiku-5-5", nil, []string{"none", "low", "medium", "high", "xhigh", "max"}},
		{"opencode", "opencode/qwen3.5-plus", nil, []string{"none", "high", "max"}},
		{"opencode", "opencode/qwen3.8-max", nil, []string{"low", "medium", "xhigh"}},
		{"opencode", "opencode/minimax-m3-free", nil, []string{"none", "thinking"}},
		{"opencode", "opencode/minimax-m3", nil, nil},
		{"opencode", "opencode/glm-4.6", nil, nil},
		{"opencode", "opencode/kimi-k2.5", nil, nil},
		{"opencode", "opencode/kimi-k2.7-code", nil, nil},
		{"opencode", "deepseek-v4.1-flash", connection, nil},
		{"opencode", "opencode/gpt-5.5", connection, nil},
		{"cursor", "opencode/gpt-5.5", nil, nil},
		{"codex", "gpt-6.1-sol-ultra", nil, nil},
		{"codex", "", nil, nil},
		{"codex", "auto", nil, nil},
	} {
		if got := ReasoningEfforts(tc.backend, tc.id, tc.connection); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s/%q: got %v, want %v", tc.backend, tc.id, got, tc.want)
		}
	}
}

func TestCodexAstraDefaultReasoningEffort(t *testing.T) {
	if got := DefaultReasoningEffort("codex", "gpt-6.3-astra"); got != "low" {
		t.Fatalf("GPT-6.3 Astra default reasoning effort = %q, want low", got)
	}
}

func TestKimiCodeReasoningEffortsUseExactCLICatalog(t *testing.T) {
	for _, tc := range []struct {
		id   string
		want []string
	}{
		{"k3", []string{"low", "high", "max"}},
		{"k3.1-pro", []string{"low", "high", "max"}},
		{"k3.1-pro-highspeed", []string{"low", "high", "max"}},
		{"k3-256k", []string{"low", "high", "max"}},
		{"kimi-for-coding", []string{"low", "high", "max"}},
		{"kimi-k3", nil},
		{"kimi-k3.1-pro", nil},
		{"kimi-k3.1-pro-highspeed", nil},
		{" k3 ", []string{"low", "high", "max"}},
		{"kimi-for-coding-highspeed", nil},
		{"kimi-k2.6", nil},
		{"kimi-k2.7-code", nil},
		{"kimi-k2.7-code-highspeed", nil},
		{"kimi-k3-unknown", nil},
		{"k3-unknown", nil},
		{"KIMI-K3", nil},
		{"", nil},
		{"auto", nil},
	} {
		t.Run(tc.id, func(t *testing.T) {
			no := false
			metadata := &modelrouting.Connection{Models: []modelrouting.Model{{
				ID:               tc.id,
				Capabilities:     modelrouting.ModelCapabilities{Reasoning: &no},
				ReasoningEfforts: []string{"medium", "ultra"},
			}}}
			for _, connection := range []*modelrouting.Connection{nil, metadata} {
				if got := ReasoningEfforts("kimi_code", tc.id, connection); !reflect.DeepEqual(got, tc.want) {
					t.Errorf("got %v, want %v (connection metadata: %t)", got, tc.want, connection != nil)
				}
			}
		})
	}
}
