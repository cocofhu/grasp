package settings

import (
	"strings"
	"testing"

	sandbox "github.com/cocofhu/grasp/plugins/sandbox/settings"
)

func TestResolveEnvironmentAndRunnerOverrides(t *testing.T) {
	var cfg PreviewConfig
	cfg.Expose.Strategy = StrategyNone
	env := map[string]string{
		"GRASP_PREVIEW_EXPOSE_STRATEGY":           " SUBDOMAIN ",
		"GRASP_PREVIEW_EXPOSE_SUBDOMAIN_BASE_URL": "https://PREVIEW.example.com:443/",
	}
	cfg.ApplyEnv(func(k string) string { return env[k] })
	opts := PolicyOptions{
		GlobalStrategy: cfg.Expose.Strategy, GlobalBaseURL: cfg.Expose.Subdomain.BaseURL,
		PublicAdvertise: "https://grasp.example.com",
		Connections: []sandbox.PreviewConnection{
			{ConnID: "inherited"},
			{ConnID: "equivalent", BaseURL: "https://preview.example.com"},
			{ConnID: "disabled", Strategy: StrategyNone},
		},
	}
	got, warnings, err := Resolve(opts)
	if err != nil || len(got) != 3 || len(warnings) != 1 || !strings.Contains(warnings[0], "preview.example.com") {
		t.Fatalf("expected one warning per canonical origin: %+v %v %v", got, warnings, err)
	}
	for i, runner := range got[:2] {
		if runner.ConnID != opts.Connections[i].ConnID || runner.Strategy != StrategySubdomain || runner.Base.Origin() != "https://preview.example.com" {
			t.Fatalf("runner %d: %+v", i, runner)
		}
	}
	if got[2].Strategy != StrategyNone || got[2].Base.Origin() != "" {
		t.Fatalf("disabled runner inherited preview base: %+v", got[2])
	}
	opts.Production = true
	if _, _, err := Resolve(opts); err == nil || !strings.Contains(err.Error(), "inherited") {
		t.Fatalf("production must reject a same-site origin at the affected runner: %v", err)
	}
}

func TestResolveRejectsInvalidRunnerWithoutPartialResult(t *testing.T) {
	const origin = "https://preview.example.org"
	for _, tc := range []struct {
		name   string
		runner sandbox.PreviewConnection
		reason string
	}{
		{"unknown strategy", sandbox.PreviewConnection{Strategy: "unsupported"}, "strategy"},
		{"missing base", sandbox.PreviewConnection{Strategy: StrategySubdomain}, "base_url"},
		{"invalid origin", sandbox.PreviewConnection{BaseURL: origin + "/path"}, "base_url"},
		{"nested origins", sandbox.PreviewConnection{BaseURL: "https://nested.preview.example.org"}, "overlaps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.runner.ConnID = "second"
			got, warnings, err := Resolve(PolicyOptions{
				PublicAdvertise: "https://grasp.example.com",
				Connections:     []sandbox.PreviewConnection{{ConnID: "first", BaseURL: origin}, tc.runner},
			})
			if got != nil || warnings != nil || err == nil || !strings.Contains(err.Error(), "second") || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("unexpected result: %+v %v %v", got, warnings, err)
			}
		})
	}
	if _, _, err := Resolve(PolicyOptions{GlobalStrategy: "unsupported"}); err == nil {
		t.Fatal("invalid defaults accepted without runners")
	}
}
