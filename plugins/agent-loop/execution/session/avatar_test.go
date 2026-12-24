package session

import (
	"testing"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/avatar"
)

func TestCreateRetryKeepsEditedAvatar(t *testing.T) {
	s, source := readySource(t)
	ctx := t.Context()
	in := conversationopsapi.CreateInput{ProjectID: source.ProjectID, RequestID: "chat-avatar", AgentName: "agentA", Title: "Proposal"}
	opened, err := s.Create(ctx, source.UserID, in)
	if err != nil {
		t.Fatal(err)
	}
	initial := avatar.Icon{Shape: opened.AvatarShape, Color: opened.AvatarColor}
	if !initial.Valid() {
		t.Fatalf("invalid generated avatar %+v", initial)
	}
	edited := avatar.Icon{Shape: "diamond", Color: "blue"}
	if edited == initial {
		edited.Color = "teal"
	}
	if _, err := s.PatchSession(ctx, opened.ID, source.UserID, conversationapi.SessionPatch{Avatar: &edited}); err != nil {
		t.Fatal(err)
	}
	replay, err := s.Create(ctx, source.UserID, in)
	if err != nil {
		t.Fatal(err)
	}
	if replay.ID != opened.ID || replay.AvatarShape != edited.Shape || replay.AvatarColor != edited.Color {
		t.Fatalf("repeated creation returned %s with %s/%s", replay.ID, replay.AvatarShape, replay.AvatarColor)
	}
	unchanged, err := s.Require(source.ID, source.UserID)
	if err != nil || unchanged.AvatarShape != source.AvatarShape || unchanged.AvatarColor != source.AvatarColor {
		t.Fatalf("other conversation changed after avatar edit: %v", err)
	}
}
