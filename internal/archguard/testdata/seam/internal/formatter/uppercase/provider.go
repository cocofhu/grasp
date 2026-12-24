package uppercase

import (
	"context"

	"example.com/formatseam/internal/formatter/api"
	"example.com/formatseam/internal/platform"
)

type Provider struct{}

var _ api.Provider = Provider{}

func (Provider) Format(_ context.Context, text string) string {
	return platform.Upper(text)
}
