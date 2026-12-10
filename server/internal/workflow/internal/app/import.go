package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/workflow/api"
	"github.com/cocofhu/grasp/internal/workflow/internal/store"
	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"
	"github.com/cocofhu/grasp/internal/workspace"
	"github.com/google/uuid"
)

func (s *Service) ValidateImport(raw []byte) (workflowgraph.ExportEnvelope, error) {
	return ValidateImport(raw, s.validateNodes)
}

// LiftInputVariables moves the editor's input-node variables into
// Graph.Variables. The editor DTO (handlers.graphNodesDTO) mirrors
// Graph.Variables into the input node config, so SaveWorkflow lifts them back.
func LiftInputVariables(g *workflowgraph.Graph) {
	for i := range g.Nodes {
		if g.Nodes[i].Type != workflowgraph.NodeTypeInput {
			continue
		}
		if raw, ok := g.Nodes[i].Config["variables"]; ok {
			var vars []workflowgraph.Variable
			if bts, err := json.Marshal(raw); err == nil && json.Unmarshal(bts, &vars) == nil {
				g.Variables = vars
			}
			delete(g.Nodes[i].Config, "variables")
		}
		return
	}
}

// ValidateImport parses and validates an import envelope.
func ValidateImport(raw []byte, validateNodes func(*workflowgraph.Graph) error) (workflowgraph.ExportEnvelope, error) {
	var env workflowgraph.ExportEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return workflowgraph.ExportEnvelope{}, apperr.Wrap(err, http.StatusBadRequest, apperr.ImportJSONInvalid, "the JSON is invalid: "+err.Error(), map[string]any{"detail": err.Error()})
	}
	if env.SchemaVersion != workflowgraph.ExportSchemaVersion {
		return workflowgraph.ExportEnvelope{}, apperr.UnsupportedImportSchema(env.SchemaVersion, workflowgraph.ExportSchemaVersion)
	}
	if strings.TrimSpace(env.Name) == "" {
		return workflowgraph.ExportEnvelope{}, errImportFieldMissing("name")
	}
	if env.Graph.Nodes == nil {
		return workflowgraph.ExportEnvelope{}, errImportFieldMissing("graph.nodes")
	}
	if env.Graph.Edges == nil {
		return workflowgraph.ExportEnvelope{}, errImportFieldMissing("graph.edges")
	}
	if env.Graph.Variables == nil {
		env.Graph.Variables = []workflowgraph.Variable{}
	}
	if err := prepareWorkflowGraph(&env.Graph); err != nil {
		return workflowgraph.ExportEnvelope{}, err
	}
	if err := validateNodes(&env.Graph); err != nil {
		return workflowgraph.ExportEnvelope{}, err
	}
	nodeIDs := make(map[string]struct{}, len(env.Graph.Nodes))
	for _, n := range env.Graph.Nodes {
		nodeIDs[n.ID] = struct{}{}
	}
	for _, e := range env.Graph.Edges {
		if _, ok := nodeIDs[e.Source]; !ok {
			return workflowgraph.ExportEnvelope{}, errImportEdgeDangling(e.ID, "source", e.Source)
		}
		if _, ok := nodeIDs[e.Target]; !ok {
			return workflowgraph.ExportEnvelope{}, errImportEdgeDangling(e.ID, "target", e.Target)
		}
	}
	if err := env.Graph.Validate(); err != nil {
		return workflowgraph.ExportEnvelope{}, err
	}
	if env.Defaults != nil {
		vars, err := workspace.MergeVars(nil, env.Defaults.Variables)
		if err != nil {
			return workflowgraph.ExportEnvelope{}, err
		}
		env.Defaults.Variables = vars
		// Repository IDs are workspace-local; bind them again after import.
		env.Defaults.Repos = nil
	}
	return env, nil
}

// Import creates a new draft workflow from a validated import envelope. A
// taken name gets a copy suffix in language l.
func (s *Service) Import(l lang.Tag, raw []byte) (api.Definition, error) {
	env, err := s.ValidateImport(raw)
	if err != nil {
		return api.Definition{}, err
	}
	var newWF api.Definition
	err = s.store.InTransaction(func(tx *store.Store) error {
		name := SuggestCopyName(l, env.Name, tx.Names())
		graph, err := deepCopyGraph(env.Graph)
		if err != nil {
			return err
		}
		now := time.Now()
		newWF = api.Definition{
			ID:          "wf-" + uuid.NewString()[:8],
			Name:        name,
			Description: env.Description,
			NeedsRepo:   env.NeedsRepo,
			Defaults:    env.Defaults,
			ShowOnHome:  false, // import never inherits Home visibility (plan g1.3)
			Graph:       graph,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		return tx.CreateWithHead(&newWF, api.VersionSourceImport)
	})
	return newWF, err
}

func errImportFieldMissing(field string) error {
	return apperr.New(http.StatusBadRequest, apperr.ImportFieldMissing, "the required field "+field+" is missing", map[string]any{"field": field})
}

func errImportEdgeDangling(edge, end, node string) error {
	return apperr.New(http.StatusBadRequest, apperr.ImportEdgeDangling, fmt.Sprintf("the %s %q of edge %s points to a node that does not exist", end, node, edge),
		map[string]any{"edge": edge, "end": end, "node": node})
}
