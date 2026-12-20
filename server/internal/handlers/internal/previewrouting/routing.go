// Package previewrouting resolves a preview Host through the configured policy.
package previewrouting

import (
	"context"

	previewexposeapi "github.com/cocofhu/grasp/internal/previewexpose/api"
	"github.com/cocofhu/grasp/internal/previewexpose/origin"
)

// MatchHost includes retired preview ticket hosts in the preview trust boundary.
func MatchHost(ctx context.Context, policy previewexposeapi.Selector, authority string) (previewexposeapi.Inbound, string, bool) {
	if policy == nil {
		return nil, "", origin.TicketHost(authority)
	}
	for _, inb := range policy.Inbounds(ctx) {
		if key, claimed := inb.MatchHost(ctx, authority); claimed {
			return inb, key, true
		}
	}
	return nil, "", policy.RetiredTicketHost(ctx, authority)
}
