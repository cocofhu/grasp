package web

import (
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/kernel/registry"
)

type Inputs struct {
	Config            *config.Config
	SetFrameAncestors func([]string) `cap:"http.frame-ancestors"`
}

type Outputs struct{}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	origins, _ := in.Config.Server.FrameAncestorOrigins()
	in.SetFrameAncestors(origins)
	return Outputs{}, nil
}
