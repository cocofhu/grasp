package api

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

func TestSessionConfigurationCatalogLimitsModelsAndHidesConnectionSecrets(t *testing.T) {
	conn := modelrouting.Connection{ID: "provider", Name: "configured", CredentialID: "private", BaseURL: "https://internal.invalid", Models: []modelrouting.Model{
		{ID: "hidden"}, {ID: "primary"}, {ID: "aux"}, {ID: "second"},
	}}
	binding := modelrouting.Binding{ModelID: "primary", AuxiliaryModelIDs: []string{"aux"}}
	var catalog CatalogConnections
	catalog.Include(conn, binding)
	first := catalog.List()
	if len(first) != 1 || len(first[0].Models) != 2 || first[0].Models[0].ID != "primary" || first[0].Models[1].ID != "aux" || first[0].CredentialID != "" || first[0].BaseURL != "" {
		t.Fatalf("unexpected connection exposed: %+v", first)
	}
	catalog.Include(conn, modelrouting.Binding{ModelID: "second"})
	if got := catalog.List(); len(got) != 1 || len(got[0].Models) != 3 || got[0].Models[2].ID != "second" || conn.Models[0].ID != "hidden" {
		t.Fatalf("connection model union mutated source or lost models: %+v", got)
	}
	efforts := CatalogEfforts(modelrouting.Configuration{Binding: binding, Backend: clicatalog.BackendOpenCode}, &conn)
	for _, id := range []string{"primary", "aux"} {
		if _, ok := efforts[id]; !ok || len(efforts) != 2 {
			t.Fatalf("efforts for unoffered models: %v", efforts)
		}
	}
}
