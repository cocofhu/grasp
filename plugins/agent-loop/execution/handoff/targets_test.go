package handoff

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
)

func TestHandoffTargetsRejectInvalidArguments(t *testing.T) {
	for _, args := range []map[string]any{
		{"userId": "alice"}, {"projectId": "project"}, {"tenantId": "tenant"}, {"sessionId": "other"},
		{"query": nil}, {"query": strings.Repeat("x", 129)}, {"after": false}, {"after": " x"}, {"after": strings.Repeat("x", 65)},
		{"limit": "1"}, {"limit": json.Number("0")}, {"limit": json.Number("51")}, {"limit": json.Number("1.00000000000000001")},
	} {
		if _, err := ListTargets(t.Context(), nil, args, nil, nil); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	if q, ok := parseTargetQuery(nil); !ok || q.limit != 20 {
		t.Fatal("missing default limit")
	}
	if q, ok := parseTargetQuery(map[string]any{"limit": json.Number("5e1")}); !ok || q.limit != 50 {
		t.Fatal("expected exact upper bound")
	}
}

func TestHandoffTargetsHideStorageErrors(t *testing.T) {
	read := func(context.Context, *conversationapi.Session, string, int) ([]conversationapi.Session, error) {
		return nil, errors.New("private database details")
	}
	result, err := ListTargets(t.Context(), &conversationapi.Session{}, nil, read, nil)
	if err == nil || strings.Contains(err.Error()+result, "private") {
		t.Fatalf("storage failure: %q, %v", result, err)
	}
}
