package web

import (
	"github.com/cocofhu/grasp/kernel/registry"
)

type Inputs struct {
	FrameAncestors    []string       `cap:"server.frame-ancestors"`
	SetFrameAncestors func([]string) `cap:"http.frame-ancestors"`
}

type Outputs struct{}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	in.SetFrameAncestors(in.FrameAncestors)
	return Outputs{}, nil
}
