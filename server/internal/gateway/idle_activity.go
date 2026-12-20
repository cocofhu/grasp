package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/cocofhu/grasp/link"
)

// RuntimeActivity includes all executing or queued turns. Project runtimes
// also count terminal commands and detached services in their workspaces.
// Failure is deliberately unknown (an error), never evidence of inactivity.
func (s *Sandbox) RuntimeActivity(ctx context.Context) (bool, error) {
	if s.mgr != nil && s.mgr.gw != nil && s.mgr.gw.guests != nil {
		return s.remoteActivity(ctx)
	}
	cmd, err := newSafeCmd("python3", "-")
	if err != nil {
		return false, err
	}
	out, err := s.creds().runInput(ctx, 10*time.Second, cmd, strings.NewReader(runtimeActivityScript))
	if err != nil {
		return false, err
	}
	var activity struct {
		Busy *bool `json:"busy"`
	}
	if err := json.Unmarshal(out, &activity); err != nil {
		return false, err
	}
	if activity.Busy == nil {
		return false, errors.New("sandbox activity probe omitted busy state")
	}
	return *activity.Busy, nil
}

func (s *Sandbox) remoteActivity(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	client, _, err := s.mgr.gw.resolveID(s.ID)
	if err != nil {
		return false, err
	}
	stream, err := client.guests.Request(ctx, s.runtimeBinding, link.Target{Service: link.Activity})
	if err != nil {
		return false, err
	}
	defer func() { _ = stream.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = stream.Close() })
	defer stop()
	var state [1]byte
	if _, err = io.ReadFull(stream, state[:]); err != nil {
		return false, err
	}
	if state[0] > 1 {
		return false, errors.New("invalid runtime activity")
	}
	return state[0] == 1, nil
}

const runtimeActivityScript = `
import json, urllib.request
with urllib.request.urlopen('http://127.0.0.1:8765/api/runtime/activity', timeout=5) as r:
    activity = json.load(r)
if not isinstance(activity.get('busy'), bool):
    raise RuntimeError('runtime did not report activity')
print(json.dumps({'busy': activity['busy']}))
`
