package runtime

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

func TestKimiCodeAuthAndSite(t *testing.T) {
	if clicatalog.DefaultConfigRoot(clicatalog.BackendKimiCode) != "/root/.kimi-code" {
		t.Fatal(clicatalog.DefaultConfigRoot(clicatalog.BackendKimiCode))
	}
	if AuthConfigFileExists(t.TempDir(), clicatalog.BackendKimiCode) {
		t.Fatal("settings.json must not satisfy Kimi Code auth")
	}
	_, err := mergeAuthEnv(clicatalog.BackendKimiCode, map[string]string{}, true)
	if err == nil || !strings.Contains(err.Error(), "订阅 API Key") || !strings.Contains(err.Error(), envauth.EnvKimiCodeAPIKey) {
		t.Fatalf("missing key: %v", err)
	}
	out, err := mergeAuthEnv(clicatalog.BackendKimiCode, map[string]string{envauth.EnvKimiCodeAPIKey: "sk-test-value"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if out["KIMI_CODE_API_KEY"] != "sk-test-value" || out[EnvKimiCodeRegion] != "intl" {
		t.Fatalf("default site: %#v", out)
	}
	out, err = mergeAuthEnv(clicatalog.BackendKimiCode, map[string]string{envauth.EnvKimiCodeAPIKey: "sk-test-value", EnvKimiCodeRegion: "domestic"}, true)
	if err != nil || out[EnvKimiCodeRegion] != "cn" {
		t.Fatalf("cn site: %v %#v", err, out)
	}
	if _, err := mergeAuthEnv(clicatalog.BackendKimiCode, map[string]string{envauth.EnvKimiCodeAPIKey: "sk-test-value", EnvKimiCodeRegion: "eu"}, true); err == nil || !strings.Contains(err.Error(), "未知的 Kimi Code 服务站点") {
		t.Fatalf("unknown site: %v", err)
	}
}

func TestKimiCodeEmptyModelStaysEmpty(t *testing.T) {
	env := map[string]string{envauth.EnvCursorAPIKey: "old-cursor-key", "KIMI_CODE_API_KEY": "old-cli-key"}
	ref := &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: "kimi"}
	err := ApplyModelBinding(env, "kimi_code", ref, func(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
		return modelrouting.Resolved{
			Backend: "kimi_code", CredentialID: "selected", Secret: "selected-test-key",
			Binding: modelrouting.Binding{Kind: "platform", CredentialID: "selected"},
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if env[envauth.EnvKimiCodeAPIKey] != "selected-test-key" || env[EnvACPBridgeModel] != "" || env[envauth.EnvCursorAPIKey] != "" || env["KIMI_CODE_API_KEY"] != "" {
		t.Fatalf("empty model was replaced or the key leaked into the CLI slot: %#v", env)
	}
}
