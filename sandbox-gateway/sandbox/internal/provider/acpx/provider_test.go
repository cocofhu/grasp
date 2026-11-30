package acpx

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"backend/internal/provider"
	"backend/internal/provider/modelconnection"
)

func TestAgentArgsUseCatalogID(t *testing.T) {
	const foreign = "request-body-not-in-catalog"
	catalog := modelconnection.Connection{
		ConnectionID:    "connection-team-a",
		ProviderID:      "gateway",
		Protocol:        modelconnection.Responses,
		BaseURL:         "https://gateway.example/v1",
		Auth:            modelconnection.Auth{Scheme: "bearer"},
		Models:          []modelconnection.Model{{ID: "alpha"}, {ID: "beta"}},
		SelectedModelID: "alpha",
	}

	t.Run("codex args hit", func(t *testing.T) {
		prepared := prepareConnection(t, provider.Codex, catalog, "beta")
		args := agentArgs([]string{"app-server"}, prepared, nil)
		if !hasArgPair(args, "-c", "model="+strconv.Quote("beta")) {
			t.Fatalf("catalog model missing: %q", args)
		}
		assertArgsOmit(t, args, foreign)
	})

	t.Run("codex args miss", func(t *testing.T) {
		prepared := prepareConnection(t, provider.Codex, catalog, foreign)
		args := agentArgs([]string{"app-server"}, prepared, nil)
		if !hasArgPair(args, "-c", "model="+strconv.Quote("alpha")) {
			t.Fatalf("primary model missing: %q", args)
		}
		assertArgsOmit(t, args, foreign)
	})

}

func prepareConnection(t *testing.T, name provider.Name, c modelconnection.Connection, requested string) modelconnection.Prepared {
	t.Helper()
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	env := []string{
		modelconnection.EnvConfig + "=" + string(data),
		modelconnection.EnvAPIKey + "=selected-secret-12345",
		"PATH=/usr/bin:/bin",
	}
	prepared, err := modelconnection.Prepare(name, env, requested, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(prepared.Cleanup)
	return prepared
}

func hasArgPair(args []string, flag, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] == value {
			return true
		}
	}
	return false
}

func assertArgsOmit(t *testing.T, args []string, forbidden string) {
	t.Helper()
	for _, arg := range args {
		if strings.Contains(arg, forbidden) {
			t.Fatalf("args contain %q: %q", forbidden, args)
		}
	}
}
