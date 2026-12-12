package runtime

import (
	"testing"
)

func TestMergeEnvIntoTemplateVarsReservedWinAndSubst(t *testing.T) {
	base := map[string]string{
		"GRASP_ARTIFACT_TOKEN": "tok",
		"vars.region":          "cn-east",
	}
	got := MergeEnvIntoTemplateVars(base, map[string]string{
		"LOG_CENTER_TOKEN":     "secret",
		"GRASP_ARTIFACT_TOKEN": "evil",
		"TEMPLATED":            "${vars.region}",
		"":                     "skip",
	})
	if got["LOG_CENTER_TOKEN"] != "secret" {
		t.Fatalf("LOG_CENTER_TOKEN=%q", got["LOG_CENTER_TOKEN"])
	}
	if got["GRASP_ARTIFACT_TOKEN"] != "tok" {
		t.Fatalf("reserved overwritten: %q", got["GRASP_ARTIFACT_TOKEN"])
	}
	if got["TEMPLATED"] != "cn-east" {
		t.Fatalf("TEMPLATED=%q", got["TEMPLATED"])
	}
}
