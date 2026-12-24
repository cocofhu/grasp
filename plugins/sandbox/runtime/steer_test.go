package runtime

import (
	"context"
	"errors"
	"testing"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

func TestSteerResult(t *testing.T) {
	boom := errors.New("boom")
	for _, tc := range []struct {
		status gateway.SteerStatus
		err    error
		want   turnqueue.SteerResult
	}{
		{gateway.SteerDelivered, nil, turnqueue.SteerJoined},
		{gateway.SteerNoTurn, nil, turnqueue.SteerDeferred},
		{gateway.SteerUnsupported, nil, turnqueue.SteerRejected},
		{gateway.SteerDeclined, nil, turnqueue.SteerDeclined},
		{gateway.SteerFailed, boom, turnqueue.SteerDeclined},
		{gateway.SteerDelivered, boom, turnqueue.SteerUnconfirmed},
		{"", context.DeadlineExceeded, turnqueue.SteerUnconfirmed},
	} {
		if got := SteerResult(tc.status, tc.err); got != tc.want {
			t.Errorf("SteerResult(%q, %v) = %v, want %v", tc.status, tc.err, got, tc.want)
		}
	}
}
