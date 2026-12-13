package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/chatsession"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func TestSteerResult(t *testing.T) {
	boom := errors.New("boom")
	for _, tc := range []struct {
		status sandbox.SteerStatus
		err    error
		want   chatsession.SteerResult
	}{
		{sandbox.SteerDelivered, nil, chatsession.SteerJoined},
		{sandbox.SteerNoTurn, nil, chatsession.SteerDeferred},
		{sandbox.SteerUnsupported, nil, chatsession.SteerRejected},
		{sandbox.SteerDeclined, nil, chatsession.SteerDeclined},
		{sandbox.SteerFailed, boom, chatsession.SteerDeclined},
		{sandbox.SteerDelivered, boom, chatsession.SteerDeclined},
		{"", context.DeadlineExceeded, chatsession.SteerDeclined},
	} {
		if got := SteerResult(tc.status, tc.err); got != tc.want {
			t.Errorf("SteerResult(%q, %v) = %v, want %v", tc.status, tc.err, got, tc.want)
		}
	}
}
