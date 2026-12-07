package consumer

import (
	"context"

	"example.com/formatseam/internal/formatter/api"
)

func Format(ctx context.Context, provider api.Provider, text string) string {
	return provider.Format(ctx, text)
}
