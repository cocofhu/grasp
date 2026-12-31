// Package excalidraw registers an optional diagram editor for artifact builds.
package excalidraw

import (
	"errors"

	"github.com/cocofhu/grasp/kernel/registry"
	artifactapi "github.com/cocofhu/grasp/plugins/artifact/api"
	"github.com/cocofhu/grasp/plugins/excalidraw/api"
	"github.com/cocofhu/grasp/plugins/excalidraw/internal/app"
)

type Inputs struct {
	RequireBase func(string)       `cap:"artifact.require-base"`
	Writer      artifactapi.Writer `cap:"artifact.writer"`
}

type Outputs struct {
	Editor api.Editor
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	if registry.IsNil(in.Writer) || in.RequireBase == nil {
		return Outputs{}, errors.New("excalidraw requires the artifact writer")
	}
	in.RequireBase(".excalidraw")
	return Outputs{Editor: app.Editor{Writer: in.Writer}}, nil
}
