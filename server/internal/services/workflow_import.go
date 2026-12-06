package services

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// LiftInputVariables moves the editor's input-node variables into
// Graph.Variables. The editor DTO (handlers.graphNodesDTO) mirrors
// Graph.Variables into the input node config, so SaveWorkflow lifts them back.
func LiftInputVariables(g *models.Graph) {
	for i := range g.Nodes {
		if g.Nodes[i].Type != models.NodeTypeInput {
			continue
		}
		if raw, ok := g.Nodes[i].Config["variables"]; ok {
			var vars []models.Variable
			if bts, err := json.Marshal(raw); err == nil && json.Unmarshal(bts, &vars) == nil {
				g.Variables = vars
			}
			delete(g.Nodes[i].Config, "variables")
		}
		return
	}
}

// ValidateImport parses and validates an import envelope.
func ValidateImport(raw []byte) (models.ExportEnvelope, error) {
	var env models.ExportEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return models.ExportEnvelope{}, apperr.Wrap(err, http.StatusBadRequest, apperr.ImportJSONInvalid, "the JSON is invalid: "+err.Error(), map[string]any{"detail": err.Error()})
	}
	if env.SchemaVersion != models.ExportSchemaVersion {
		return models.ExportEnvelope{}, errSchemaUnsupported(env.SchemaVersion, models.ExportSchemaVersion)
	}
	if strings.TrimSpace(env.Name) == "" {
		return models.ExportEnvelope{}, errImportFieldMissing("name")
	}
	if env.Graph.Nodes == nil {
		return models.ExportEnvelope{}, errImportFieldMissing("graph.nodes")
	}
	if env.Graph.Edges == nil {
		return models.ExportEnvelope{}, errImportFieldMissing("graph.edges")
	}
	if env.Graph.Variables == nil {
		env.Graph.Variables = []models.Variable{}
	}
	if err := prepareWorkflowGraph(&env.Graph); err != nil {
		return models.ExportEnvelope{}, err
	}
	if err := nodereg.ValidateNodeTypes(&env.Graph); err != nil {
		return models.ExportEnvelope{}, err
	}
	nodeIDs := make(map[string]struct{}, len(env.Graph.Nodes))
	for _, n := range env.Graph.Nodes {
		nodeIDs[n.ID] = struct{}{}
	}
	for _, e := range env.Graph.Edges {
		if _, ok := nodeIDs[e.Source]; !ok {
			return models.ExportEnvelope{}, errImportEdgeDangling(e.ID, "source", e.Source)
		}
		if _, ok := nodeIDs[e.Target]; !ok {
			return models.ExportEnvelope{}, errImportEdgeDangling(e.ID, "target", e.Target)
		}
	}
	if err := env.Graph.Validate(); err != nil {
		return models.ExportEnvelope{}, err
	}
	if env.Defaults != nil {
		vars, err := mergeWorkspaceVars(nil, env.Defaults.Variables)
		if err != nil {
			return models.ExportEnvelope{}, err
		}
		env.Defaults.Variables = vars
		// Repository IDs are workspace-local; bind them again after import.
		env.Defaults.Repos = nil
	}
	return env, nil
}

// Import creates a new draft workflow from a validated import envelope. A
// taken name gets a copy suffix in language l.
func (s *WorkflowService) Import(l lang.Tag, raw []byte) (models.WorkflowDef, error) {
	env, err := ValidateImport(raw)
	if err != nil {
		return models.WorkflowDef{}, err
	}
	var newWF models.WorkflowDef
	err = s.db.Transaction(func(tx *gorm.DB) error {
		svc := &WorkflowService{db: tx}
		name := SuggestCopyName(l, env.Name, svc.listNames())
		graph, err := deepCopyGraph(env.Graph)
		if err != nil {
			return err
		}
		now := time.Now()
		newWF = models.WorkflowDef{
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
		return createWorkflowWithHead(tx, &newWF, models.VersionSourceImport)
	})
	return newWF, err
}

func errSchemaUnsupported(version, supported int) error {
	return apperr.New(http.StatusBadRequest, apperr.ImportSchemaUnsupported, fmt.Sprintf("schemaVersion %d is not supported; only schemaVersion=%d is", version, supported),
		map[string]any{"version": version, "supported": supported})
}

func errImportFieldMissing(field string) error {
	return apperr.New(http.StatusBadRequest, apperr.ImportFieldMissing, "the required field "+field+" is missing", map[string]any{"field": field})
}

func errImportEdgeDangling(edge, end, node string) error {
	return apperr.New(http.StatusBadRequest, apperr.ImportEdgeDangling, fmt.Sprintf("the %s %q of edge %s points to a node that does not exist", end, node, edge),
		map[string]any{"edge": edge, "end": end, "node": node})
}
