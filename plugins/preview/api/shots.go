package api

import "context"

// Thumbnail has no object key, URL query or sandbox credentials.
type Thumbnail struct {
	Version string `json:"version,omitempty"`
	TakenAt int64  `json:"takenAt,omitempty"`
	Pending bool   `json:"pending"`
	Failed  bool   `json:"failed"`
}

// ProjectPreview contains display data only. An external address is reduced
// to its hostname before leaving the preview service.
type ProjectPreview struct {
	SessionID    string     `json:"sessionId"`
	SpaceID      string     `json:"spaceId"`
	Title        string     `json:"title"`
	Registration uint       `json:"registration"`
	Label        string     `json:"label"`
	Port         int        `json:"port"`
	Domain       string     `json:"domain,omitempty"`
	Thumbnail    *Thumbnail `json:"thumbnail,omitempty"`
	Running      bool       `json:"running"`
	Healthy      *bool      `json:"healthy,omitempty"`
}

type Shots interface {
	ProjectPreviews(ctx context.Context, owner, project, space string, offset int, enabled bool) ([]ProjectPreview, int64, error)
	Thumbnail(context.Context, uint) Thumbnail
	ReadShot(context.Context, string, uint, string, int) ([]byte, error)
	ChangeShot(context.Context, string, uint, bool) error
	AutoShots(context.Context, string) (bool, error)
	SetAutoShots(context.Context, string, bool) error
}
