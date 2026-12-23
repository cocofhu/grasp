package pageharness

import (
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/http/mount"
)

func TestPreviewPickScript(t *testing.T) {
	var installed mount.PageHarness
	_, err := Register(registry.Env{}, Inputs{Install: func(harness mount.PageHarness) error {
		installed = harness
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := installed.Head(false); got != `<script defer src="/preview-pick.js"></script>` {
		t.Fatalf("unexpected headless markup: %s", got)
	}
	if got := installed.Head(true); got != `<script defer data-grasp-web src="/preview-pick.js"></script>` {
		t.Fatalf("unexpected Web markup: %s", got)
	}
	body := string(installed.Script)
	for _, needle := range []string{
		"grasp-embed:pick",
		"grasp-embed:ready",
		"/__grasp/embed-origin",
		"data-role=\"artifact\"",
		"/artifacts",
		"setArtifactOpen",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("script missing %q", needle)
		}
	}
}

func TestRegistrationReportsHostError(t *testing.T) {
	failure := errors.New("already installed")
	_, err := Register(registry.Env{}, Inputs{Install: func(mount.PageHarness) error { return failure }})
	if !errors.Is(err, failure) {
		t.Fatalf("expected host error, got %v", err)
	}
}
