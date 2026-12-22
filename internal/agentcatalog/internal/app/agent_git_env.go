package app

import "github.com/cocofhu/grasp/internal/envauth"

func withoutGitAuthorizationBindings(bindings map[string]*string) map[string]*string {
	if bindings == nil {
		return nil
	}
	out := make(map[string]*string, len(bindings))
	for key, value := range bindings {
		if !envauth.IsGitAuthorizationEnvKey(key) {
			out[key] = value
		}
	}
	return out
}

func withoutGitAuthorizationEnv(env map[string]string) map[string]string {
	if env == nil {
		return nil
	}
	out := make(map[string]string, len(env))
	for key, value := range env {
		if !envauth.IsGitAuthorizationEnvKey(key) {
			out[key] = value
		}
	}
	return out
}
