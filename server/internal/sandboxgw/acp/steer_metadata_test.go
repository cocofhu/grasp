package acp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

func TestSteerAttachmentMetadataUsesTheDeliveredLocalRequest(t *testing.T) {
	ref := "blob:" + strings.Repeat("a", 64)
	client := &ACPClient{steerWaits: map[string]pendingSteer{
		"local": {opID: "turn", attachments: steerImageMetadata([]models.PromptImage{
			{Ref: ref, Name: "diagram.png", MimeType: "image/png", SizeBytes: 24, Data: "synthetic"},
		})},
	}}
	frame := json.RawMessage(`{"op":"event","opId":"turn","data":{"type":"user_steer","steerId":"local","text":"","imageURLs":["data:image/png;base64,AA=="],"steerAttachments":[{"ref":"bridge-override","mimeType":"image/png"}]}}`)
	reply := NewReply(lang.EN)
	reply.Add(client.recordSteerAttachments(frame))
	items := reply.SteerItems()
	if len(items) != 1 || len(items[0].Attachments) != 1 {
		t.Fatalf("missing delivered steer images: %#v", items)
	}

	image := items[0].Attachments[0]
	if image.Ref != ref || image.SizeBytes != 24 || image.Name != "diagram.png" || image.Data != "" {
		t.Fatalf("unexpected delivered attachment metadata: %#v", image)
	}

	wrongTurn := json.RawMessage(strings.Replace(string(frame), `"opId":"turn"`, `"opId":"other"`, 1))
	mismatched := NewReply(lang.EN)
	mismatched.Add(client.recordSteerAttachments(wrongTurn))
	if result := mismatched.SteerItems(); len(result) != 1 || len(result[0].Attachments) != 0 {
		t.Fatalf("wrong-turn event gained attachment metadata: %#v", result)
	}
}
