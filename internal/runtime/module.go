package runtime

import (
	"github.com/cocofhu/grasp/internal/runtime/adapter/claudecode"
	"github.com/cocofhu/grasp/internal/runtime/adapter/codebuddy"
	"github.com/cocofhu/grasp/internal/runtime/adapter/codex"
	"github.com/cocofhu/grasp/internal/runtime/adapter/cursor"
	"github.com/cocofhu/grasp/internal/runtime/adapter/deepseekharness"
	"github.com/cocofhu/grasp/internal/runtime/adapter/kimicode"
	"github.com/cocofhu/grasp/internal/runtime/adapter/opencode"
	"github.com/cocofhu/grasp/internal/runtime/adapter/trae"
	"github.com/cocofhu/grasp/internal/runtime/api"
)

func newAgentAdapterRegistry[P any]() *api.Registry[P] {
	registry := &api.Registry[P]{}
	registry.Register(cursor.New[P]())
	registry.Register(claudecode.New[P]())
	registry.Register(codebuddy.New[P]())
	registry.Register(trae.New[P]())
	registry.Register(opencode.New[P]())
	registry.Register(codex.New[P]())
	registry.Register(deepseekharness.New[P]())
	registry.Register(kimicode.New[P]())
	return registry
}
