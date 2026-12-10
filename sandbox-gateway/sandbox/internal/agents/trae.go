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
	})
}

func traeArgs(model string) []string {
	_, err := os.Stat(traeV2Marker)
	return traeCommand(model, err == nil)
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
