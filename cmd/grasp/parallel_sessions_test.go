package main

import (
	"fmt"
	"testing"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

func TestIndependentSessionsCanRunAcrossReplicas(t *testing.T) {
	cfg := compiledIntegrationConfig(t)
	a, _ := openConfiguredServices(t, cfg)
	b, _ := openConfiguredServices(t, cfg)
	nodes := []*turnqueue.PendingStore{a.Conversation.Queues, b.Conversation.Queues}
	for i := range 20 {
		id := fmt.Sprintf("session-%d", i)
		payload := fmt.Appendf(nil, `{"ID":%q,"Claim":%q}`, id, id)
		turns := []turnqueue.PendingTurn{{ID: id, Started: true, Payload: payload}}
		if err := nodes[i%len(nodes)].Fenced().Save(id, turns); err != nil {
			t.Fatalf("start %s: %v", id, err)
		}
	}
}
