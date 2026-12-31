package agents

import (
	"os"
	"strconv"
	"strings"

	"backend/internal/envutil"
	"backend/internal/provider"
	"backend/internal/provider/acpx"
)

const (
	envTraeCLIToken = provider.TraePlatformEnv
	envTraeRegion   = "ACP_TRAE_REGION"
	envTraeCLIHost  = "TRAECLI_HOST"
	traeIntlHost    = "https://www.trae.ai"
	traeV2Marker    = "/etc/grasp-trae-acp-v2"
	traePATMethod   = "trae-tob-pat"
)

// traeProvider spawns `traecli acp serve`; unlike the other ACP CLIs Trae takes
// its model on argv.
func traeProvider() provider.Provider {
	return acpx.New(acpx.Spec{
		AgentName:  provider.Trae,
		Runtime:    provider.TraeRuntime,
		ConfigRoot: provider.TraeConfigRoot,
		Bin:        provider.TraeBinary,
		ArgsFn:     traeArgs,
		AuthEnvFn:  traeAuthEnv,
		AuthMethodFn: func(env []string) string {
			return traeAuthMethod(env, traeV2Installed())
		},
	})
}

func traeArgs(model string) []string {
	return traeCommand(model, traeV2Installed())
}

func traeV2Installed() bool {
	_, err := os.Stat(traeV2Marker)
	return err == nil
}

func traeAuthMethod(env []string, v2 bool) string {
	if v2 && envutil.Get(env, envTraeCLIToken) != "" {
		return traePATMethod
	}
	return ""
}

func traeCommand(model string, v2 bool) []string {
	if model == "" {
		model = "auto"
	}
	if v2 {
		return []string{"-c", "model=" + strconv.Quote(model), "acp", "serve"}
	}
	return []string{"acp", "serve", "--model", model}
}

// traeAuthEnv normalizes the token alias and maps an international
// ACP_TRAE_REGION onto TRAECLI_HOST unless the host is set explicitly; the CN
// default leaves the host unset.
func traeAuthEnv(env []string) []string {
	// Use the current chat's staged AGENTS.md, including a custom config
	// root. Never inherit a different chat's home from the parent process.
	if root := strings.TrimSpace(envutil.Get(env, "CONFIG_ROOT")); root != "" {
		env = envutil.Upsert(env, "TRAE_HOME", root)
	}
	if val := envutil.FirstNonEmpty(provider.TraeAuthKeys()...); val != "" {
		env = envutil.Upsert(env, envTraeCLIToken, val)
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv(envTraeRegion))) {
	case "intl", "international", "public", "ai":
		if strings.TrimSpace(os.Getenv(envTraeCLIHost)) == "" {
			env = envutil.Upsert(env, envTraeCLIHost, traeIntlHost)
		}
	}
	return env
}
