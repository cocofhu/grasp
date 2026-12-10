package agents

import (
	"slices"
	"testing"

	"backend/internal/envutil"
)

func TestTraeArgs(t *testing.T) {
	if got := traeCommand("", false); !slices.Equal(got, []string{"acp", "serve", "--model", "auto"}) {
		t.Fatalf("default model args = %q", got)
	}
	if got := traeCommand("doubao", false); !slices.Equal(got, []string{"acp", "serve", "--model", "doubao"}) {
		t.Fatalf("selected model args = %q", got)
	}
	if got := traeCommand("gpt-5", true); !slices.Equal(got, []string{"-c", `model="gpt-5"`, "acp", "serve"}) {
		t.Fatalf("selected model args on Trae CLI 2 = %q", got)
	}
}

func TestTraeAuthEnv(t *testing.T) {
	t.Setenv("TRAECLI_PERSONAL_ACCESS_TOKEN", "")
	t.Setenv("TRAE_API_KEY", "")
	t.Setenv("ACP_TRAE_API_KEY", "tok")
	t.Setenv("TRAECLI_HOST", "")

	t.Setenv("ACP_TRAE_REGION", "intl")
	env := traeAuthEnv(nil)
	if envutil.Get(env, "TRAECLI_PERSONAL_ACCESS_TOKEN") != "tok" {
		t.Fatalf("token alias not normalized: %q", env)
	}
	if envutil.Get(env, "TRAECLI_HOST") != traeIntlHost {
		t.Fatalf("intl region must set the host: %q", env)
	}

	t.Setenv("ACP_TRAE_REGION", "cn")
	if host := envutil.Get(traeAuthEnv(nil), "TRAECLI_HOST"); host != "" {
		t.Fatalf("cn region must leave the host unset, got %q", host)
	}

	t.Setenv("ACP_TRAE_REGION", "intl")
	t.Setenv("TRAECLI_HOST", "https://custom.example")
	if slices.Contains(traeAuthEnv(nil), "TRAECLI_HOST="+traeIntlHost) {
		t.Fatal("an explicit host must win over the region default")
	}
}

func TestTraeAuthMethod(t *testing.T) {
	env := []string{"TRAECLI_PERSONAL_ACCESS_TOKEN=fixture-token"}
	if got := traeAuthMethod(env, true); got != "trae-tob-pat" {
		t.Fatalf("Trae CLI 2 PAT authentication method = %q", got)
	}
	if got := traeAuthMethod(env, false); got != "" {
		t.Fatalf("legacy Trae authentication method = %q", got)
	}
	if got := traeAuthMethod(nil, true); got != "" {
		t.Fatalf("Trae CLI 2 method without configured PAT = %q", got)
	}
}
