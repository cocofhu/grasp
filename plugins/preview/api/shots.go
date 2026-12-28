package api

import "context"

// Thumbnail has no object key, URL query or sandbox credentials.
type Thumbnail struct {
	Version string `json:"version,omitempty"`
	TakenAt int64  `json:"takenAt,omitempty"`
	Pending bool   `json:"pending"`
	Failed  bool   `json:"failed"`
}

type Shots interface {
	Thumbnail(context.Context, uint) Thumbnail
	ReadShot(context.Context, string, uint, string, int) ([]byte, error)
	ChangeShot(context.Context, string, uint, bool) error
	AutoShots(context.Context, string) (bool, error)
	SetAutoShots(context.Context, string, bool) error
}
