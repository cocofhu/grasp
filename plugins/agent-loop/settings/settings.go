// Package settings owns agent-loop deployment options and their environment overrides.
package settings

import (
	"fmt"
	"strconv"

	source "github.com/cocofhu/grasp/kernel/config"
)

type EngineConfig struct {
	MaxConcurrentTurns int `yaml:"max_concurrent_turns"`
}

func (engine *EngineConfig) ApplyEnv(env source.Env) error {
	if v := env("GRASP_MAX_CONCURRENT_TURNS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid GRASP_MAX_CONCURRENT_TURNS: %w", err)
		}
		engine.MaxConcurrentTurns = n
	}
	return nil
}

func (engine EngineConfig) Validate() error {
	if engine.MaxConcurrentTurns < 0 {
		return fmt.Errorf("engine.max_concurrent_turns must be nonnegative")
	}
	return nil
}
