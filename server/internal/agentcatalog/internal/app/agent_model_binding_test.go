package app

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcatalog/api/profile"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
)

func TestAgentSavesOnlyNamedModelReferencesOrDraft(t *testing.T) {
	s := NewAgentService(t.TempDir())
	if err := s.Save(Agent{Name: "draft", AcpBackend: "codex"}); err != nil {
		t.Fatal(err)
	}
	for _, binding := range []*modelrouting.AgentBinding{
		{Kind: "inherit"}, {Kind: "platform"}, {Kind: "connection"},
		{Kind: "configuration", ConfigurationID: "named", ConfigurationIDs: []string{"other"}},
	} {
		if err := s.Save(Agent{Name: "invalid", AcpBackend: "codex", ModelBinding: binding}); !errors.Is(err, profile.ErrInvalidAgent) {
			t.Fatalf("invalid reference accepted: %v", err)
		}
	}
	called := false
	s.SetModelBindingResolver(func(backend string, binding *modelrouting.AgentBinding) error {
		called = backend == "codex" && binding.ConfigurationID == "named"
		return errors.New("model configuration is disabled")
	})
	if err := s.Save(Agent{Name: "rejected", AcpBackend: "codex", ModelBinding: &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: "named"}}); !errors.Is(err, profile.ErrInvalidAgent) || !called {
		t.Fatal("named selection did not validate its saved configuration")
	}
	if s.Exists("rejected") {
		t.Fatal("invalid configuration persisted")
	}
	s.SetModelBindingResolver(func(string, *modelrouting.AgentBinding) error { return nil })
	if err := s.Save(Agent{Name: "named", AcpBackend: "codex", ModelBinding: &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: "named"}, Env: map[string]string{"ACP_BRIDGE_MODEL": "old", "OPENAI_BASE_URL": "https://old.example", "KEEP": "1"}}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get("named")
	if got.ModelBinding == nil || got.ModelBinding.ConfigurationID != "named" || got.Env["ACP_BRIDGE_MODEL"] != "" || got.Env["OPENAI_BASE_URL"] != "" || got.Env["KEEP"] != "1" {
		t.Fatal("configuration reference was not the single source of model routing")
	}
}

func TestAgentBindsDifferentToolsWithoutChangingItsDefault(t *testing.T) {
	s := NewAgentService(t.TempDir())
	backends := map[string]string{"daily": "codex", "review": "claude_code"}
	s.SetModelConfigurationResolver(func(binding *modelrouting.AgentBinding) (string, error) {
		backend := backends[binding.ConfigurationID]
		if backend == "" {
			return "", errors.New("configuration missing")
		}
		return backend, nil
	})
	validated := map[string]string{}
	s.SetModelBindingResolver(func(backend string, binding *modelrouting.AgentBinding) error {
		if backends[binding.ConfigurationID] != backend {
			return errors.New("backend mismatch")
		}
		validated[binding.ConfigurationID] = backend
		return nil
	})
	ref := &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: "daily", ConfigurationIDs: []string{"daily", "review"}}
	if err := s.Save(Agent{Name: "multi", AcpBackend: "cursor", ModelBinding: ref}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get("multi")
	if got.AcpBackend != "codex" || !reflect.DeepEqual(got.ModelBinding, ref) || !reflect.DeepEqual(validated, backends) {
		t.Fatalf("saved route: %+v, validations=%v", got, validated)
	}
	bad := *ref
	bad.ConfigurationIDs = []string{"daily", "missing"}
	if err := s.Save(Agent{Name: "bad-set", AcpBackend: "codex", ModelBinding: &bad}); !errors.Is(err, profile.ErrInvalidAgent) || s.Exists("bad-set") {
		t.Fatalf("invalid alternate was saved: %v", err)
	}
}

func TestAgentRejectsMixedBindingsOnDisk(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "mixed")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"inheritModel":false,"modelBinding":{"kind":"configuration","configurationId":"daily","auxiliaryModelIds":["other"]}}`)
	if err := os.WriteFile(filepath.Join(dir, "agent.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, found := NewAgentService(root).Get("mixed"); found {
		t.Fatal("invalid local configuration remained available for execution")
	}
	if got := NewSharedAgentService(dir).Get(); got.ModelBinding != nil {
		t.Fatal("loaded an invalid installation model configuration")
	}
}
