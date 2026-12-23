package sandboxops

import "github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"

// envTracker labels keys that a layering stage added or changed.
type envTracker struct {
	sources map[string]string
	prev    map[string]string
}

func newEnvTracker() *envTracker {
	return &envTracker{sources: map[string]string{}, prev: map[string]string{}}
}

func (t *envTracker) mark(env map[string]string, label envauth.EnvSource) {
	for k, v := range env {
		if old, ok := t.prev[k]; !ok || old != v {
			t.sources[k] = string(label)
		}
	}
	for k := range t.prev {
		if _, ok := env[k]; !ok {
			delete(t.sources, k)
		}
	}
	t.prev = make(map[string]string, len(env))
	for k, v := range env {
		t.prev[k] = v
	}
}
