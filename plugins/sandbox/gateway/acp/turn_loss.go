package acp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/link"
)

// ErrWorkerLost requires positive evidence from the authorized Gateway launch
// or the Runner supervisor. Transport failures must stay recoverable.
var ErrWorkerLost = errors.New("original turn worker is gone")

type originKey struct{}
type turnOrigin struct{ chat, binding string }

func WithTurnOrigin(ctx context.Context, chat, binding, worker string) context.Context {
	return context.WithValue(WithWorkerGeneration(ctx, worker), originKey{}, turnOrigin{chat, binding})
}

func (c *ACPClient) WithRuntimeBinding(binding string) *ACPClient {
	c.runtimeBinding = binding
	return c
}

func (c *ACPClient) RuntimeBinding() string { return c.runtimeBinding }

func (c *ACPClient) checkOrigin(ctx context.Context) error {
	origin, _ := ctx.Value(originKey{}).(turnOrigin)
	if origin.chat != "" && origin.chat != c.chatID {
		return fmt.Errorf("%w: chat changed", ErrWorkerLost)
	}
	if origin.binding != "" && origin.binding != c.runtimeBinding {
		if c.runtimeBinding == "" {
			return ErrResumePending
		}
		return fmt.Errorf("%w: sandbox launch changed", ErrWorkerLost)
	}
	return nil
}

func (c *ACPClient) turnLoss(uri string, response *http.Response) error {
	if response == nil || response.StatusCode != http.StatusGone || !strings.HasPrefix(uri, link.TurnObservePath+"?") {
		return nil
	}
	proof := response.Header.Get(link.TurnLossHeader)
	reason, ok := link.VerifyTurnLoss([]byte(c.password), uri, c.chatGeneration, proof)
	if !ok {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrWorkerLost, reason)
}
