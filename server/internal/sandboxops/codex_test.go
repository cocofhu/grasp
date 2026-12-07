package sandboxops

import (
	"errors"
	"testing"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func TestLiveCodexRefused(t *testing.T) {
	if liveCodexRefused(&sandbox.ChatResult{ErrorText: "Rotated the refresh token and kept the session"}, nil) {
		t.Fatal("a successful turn mentioning tokens is not a refusal")
	}
	if !liveCodexRefused(&sandbox.ChatResult{Failed: true, ErrorText: "unexpected status 401 Unauthorized: Missing bearer, url: https://api.openai.com/v1/responses"}, nil) {
		t.Fatal("a 401 login failure is a refusal")
	}
	if !liveCodexRefused(nil, errors.New("failed to refresh token")) {
		t.Fatal("a refresh failure error is a refusal")
	}
}
