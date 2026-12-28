package attachments

import (
	"context"
	"errors"
)

var ErrNotFound = errors.New("artifact not found")

// Turn is frozen before starting an import and revalidated before
// publishing. A late upload must never attach itself to the next human turn.
type Turn struct {
	ChatID    string
	Claim     string
	SessionID string
	TurnID    string
	ContextID string

	SandboxID uint
}

type turnKey struct{}

// WithTurn fixes the originating turn before file transfer begins.
func WithTurn(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, turnKey{}, id)
}

func TurnID(ctx context.Context) string {
	id, _ := ctx.Value(turnKey{}).(string)
	return id
}
