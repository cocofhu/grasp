package projects

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/png"
	"slices"
	"strings"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

func validIcon(icon api.ProjectIcon) bool {
	if icon.Color < 0 || icon.Color >= 8 {
		return false
	}
	switch icon.Type {
	case api.IconPreset:
		return slices.Contains([]string{"leaf", "arcs", "spark", "tiles", "peaks", "lines", "ribbon", "petals", "bars"}, icon.Name)
	case api.IconGlyph:
		return slices.Contains([]string{"globe", "server", "terminal", "layers", "doc", "task", "flask", "robot", "brain",
			"dashboard", "mobile", "monitor", "chat", "image", "chart", "infinity", "git", "star"}, icon.Name)
	case api.IconImage:
		// The client renders PNG/JPEG/WebP into a small PNG. Bound dimensions
		// before decoding and never persist arbitrary remote image URLs.
		data, ok := strings.CutPrefix(icon.Name, "data:image/png;base64,")
		if !ok || len(data) > 128<<10 {
			return false
		}
		raw, err := base64.StdEncoding.Strict().DecodeString(data)
		if err != nil {
			return false
		}
		size, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil || size.Width > 128 || size.Height > 128 {
			return false
		}
		_, err = png.Decode(bytes.NewReader(raw))
		return err == nil
	}
	return false
}

func (s *Service) SetIcon(ctx context.Context, user, projectID string, icon api.ProjectIcon) (api.Project, error) {
	if !validIcon(icon) {
		return api.Project{}, invalid("invalid project icon")
	}
	project, err := s.project(ctx, user, projectID)
	if err != nil {
		return api.Project{}, err
	}
	project.Icon = &icon
	if err := s.store.SaveIcon(ctx, &project); err != nil {
		return api.Project{}, err
	}
	rows, err := s.views(ctx, []store.Project{project})
	if err != nil {
		return api.Project{}, err
	}
	return rows[0], nil
}
