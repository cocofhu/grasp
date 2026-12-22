package formatter

import (
	"example.com/formatseam/internal/formatter/api"
	"example.com/formatseam/internal/formatter/uppercase"
)

func NewRegistry() *api.Registry {
	var registry api.Registry
	registry.Register(api.Uppercase, uppercase.Provider{})
	return &registry
}
