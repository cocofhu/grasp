package previewexpose

import (
	"errors"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/preview-expose/api"
	"github.com/cocofhu/grasp/plugins/preview-expose/settings"
)

type Inputs struct {
	Config *settings.PolicyOptions
}

type Outputs struct {
	Selector api.Selector `cap:"preview-expose.selector"`
}

// Register binds the immutable startup policy used by MCP and HTTP. Loading
// a new config file must not change the meaning of tickets already issued.
func Register(_ registry.Env, in Inputs) (Outputs, error) {
	if in.Config == nil {
		return Outputs{}, errors.New("preview-expose requires a startup configuration")
	}
	selector, _, err := NewPolicy(*in.Config)
	if err != nil {
		return Outputs{}, err
	}
	for _, s := range selector.Summaries() {
		ev := log.Info().Str("connection", s.ConnID).Str("strategy", s.Strategy)
		if s.BaseURL != "" {
			ev = ev.Str("base_url", s.BaseURL)
		}
		ev.Msg("preview expose strategy configured")
	}
	return Outputs{Selector: selector}, nil
}
