package handler

import (
	"testing"

	"github.com/gin-gonic/gin"
)

func TestCapabilitiesExposeChatInstructions(t *testing.T) {
	t.Setenv("CONFIG_ROOT", "/chat/config")
	config := BuildCapabilities(nil)["config"].(gin.H)
	if config["instructions"].(gin.H)["path"] != "/chat/config/AGENTS.md" {
		t.Fatalf("unexpected instructions path: %v", config)
	}
	if _, found := config["rules"]; found {
		t.Fatal("advertised retired instructions directory")
	}
}
