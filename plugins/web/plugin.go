package web

import (
	"github.com/cocofhu/grasp/kernel/registry"
)

type Inputs struct {
	FrameAncestors []string             `cap:"server.frame-ancestors"`
	InstallWeb     func([]string) error `cap:"http.frame-ancestors"`
}

type Outputs struct{}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	return Outputs{}, in.InstallWeb(in.FrameAncestors)
}
