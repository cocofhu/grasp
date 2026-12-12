package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/repository"
	"github.com/cocofhu/grasp/internal/workflow/api"
	"github.com/cocofhu/grasp/internal/workflow/internal/store"
	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"
	"github.com/cocofhu/grasp/internal/workspace"
	"github.com/google/uuid"
)

type Service struct {
	store         *store.Store
	skills        agentapi.Getter
	projects      projectapi.Existence
	validateNodes func(*workflowgraph.Graph) error
	remove        func(context.Context, string) error
}

func New(records *store.Store, projects projectapi.Existence, skills agentapi.Getter, validateNodes func(*workflowgraph.Graph) error, remove func(context.Context, string) error) *Service {
	return &Service{
		store:         records,
		skills:        skills,
		projects:      projects,
		validateNodes: validateNodes,
		remove:        remove,
	}
}

// SetAgents wires the Agent catalog for callers that configure it after construction.
func (s *Service) SetAgents(skills agentapi.Getter) { s.skills = skills }

func (s *Service) List() []api.Definition { return s.store.List() }

func (s *Service) Get(id string) (api.Definition, bool) {
	head, err := s.store.Head(id)
	if err != nil {
		return api.Definition{}, false
	}
	return head, true
}

func (s *Service) NameExists(name, excludeID string) bool {
	return s.store.NameExists(name, excludeID)
}

func (s *Service) ValidateName(name, excludeID string) error {
	if strings.TrimSpace(name) == "" {
		return api.ErrEmptyWorkflowName
	}
	if s.NameExists(name, excludeID) {
		return api.ErrWorkflowNameExists
	}
	return nil
}

// SuggestCopyName returns the first unused copy name in language l:
// "{source} copy", then "{source} copy (2)", "(3)", ….
func SuggestCopyName(l lang.Tag, sourceName string, existingNames []string) string {
	existing := make(map[string]struct{}, len(existingNames))
	for _, n := range existingNames {
		existing[n] = struct{}{}
	}
	candidate := prompts.Text(l, prompts.WorkflowCopyName, prompts.Args{"Name": sourceName})
	for n := 2; ; n++ {
		if _, ok := existing[candidate]; !ok {
			return candidate
		}
		candidate = prompts.Text(l, prompts.WorkflowCopyNameNumbered, prompts.Args{"Name": sourceName, "N": n})
	}
}

// CopyPreview returns a unique suggested name for copying the source workflow.
func (s *Service) CopyPreview(l lang.Tag, id string) (suggestedName, sourceName, sourceID string, err error) {
	src, ok := s.Get(id)
	if !ok {
		return "", "", "", api.ErrWorkflowNotFound
	}
	return SuggestCopyName(l, src.Name, s.store.Names()), src.Name, src.ID, nil
}

func deepCopyGraph(g workflowgraph.Graph) (workflowgraph.Graph, error) {
	b, err := json.Marshal(g)
	if err != nil {
		return workflowgraph.Graph{}, err
	}
	var out workflowgraph.Graph
	if err := json.Unmarshal(b, &out); err != nil {
		return workflowgraph.Graph{}, err
	}
	return out, nil
}

// Copy creates a draft v1 clone of the source workflow's editable definition.
// Run records and version history are not copied.
func (s *Service) Copy(sourceID, name string) (api.Definition, error) {
	var newWF api.Definition
	err := s.store.InTransaction(func(tx *store.Store) error {
		svc := &Service{store: tx}
		src, ok := svc.Get(sourceID)
		if !ok {
			return api.ErrWorkflowNotFound
		}
		if err := svc.ValidateName(name, ""); err != nil {
			return err
		}
		graph, err := deepCopyGraph(src.Graph)
		if err != nil {
			return err
		}
		if err := prepareWorkflowGraph(&graph); err != nil {
			return err
		}
		now := time.Now()
		newWF = api.Definition{
			ID:          "wf-" + uuid.NewString()[:8],
			Name:        name,
			Description: src.Description,
			NeedsRepo:   src.NeedsRepo,
			Defaults:    src.Defaults,
			ShowOnHome:  false, // copies never inherit Home visibility (plan g1.3)
			Version:     1,
			Graph:       graph,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		return tx.CreateWithHead(&newWF, api.VersionSourceSave)
	})
	return newWF, err
}

// BoundRepos trims and dedupes the bound repositories and checks each exists.
func (s *Service) BoundRepos(in []repository.RepoChoice) ([]repository.RepoChoice, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]repository.RepoChoice, 0, len(in))
	seen := map[string]bool{}
	for _, r := range in {
		id := strings.TrimSpace(r.ProjectID)
		if id == "" || seen[id] {
			continue
		}
		exists, err := s.projects.Exists(id)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, apperr.New(http.StatusBadRequest, apperr.WorkflowRepoNotFound, fmt.Sprintf("repository %s bound to the workflow does not exist", id), map[string]any{"repo": id})
		}
		branch := strings.TrimSpace(r.Branch)
		if strings.ContainsAny(branch, " |,") {
			return nil, apperr.New(http.StatusBadRequest, apperr.BranchInvalidRepo, fmt.Sprintf("the branch of repository %s cannot contain spaces, | or ,", id), map[string]any{"repo": id})
		}
		seen[id] = true
		out = append(out, repository.RepoChoice{ProjectID: id, Branch: branch})
	}
	return out, nil
}

// Save creates or updates a workflow definition from the editor (Source=save).
func (s *Service) Save(wf *api.Definition) error {
	return s.SaveAs(wf, api.VersionSourceSave)
}

// SaveAs creates or updates a workflow definition. Create stores v1. On update,
// identical graph/name/description is a version no-op (non-versioned settings
// such as NeedsRepo / ShowOnHome still persist); any content
// change appends Version+1 with the given source in one transaction.
// The incoming Version/PublishedVersion are ignored: the service owns them.
func (s *Service) SaveAs(wf *api.Definition, source api.VersionSource) error {
	if err := prepareWorkflowGraph(&wf.Graph); err != nil {
		return err
	}
	existing, err := s.store.Head(wf.ID)
	if err != nil {
		return s.createWorkflow(wf, source)
	}
	if wf.Defaults == nil {
		wf.Defaults = existing.Defaults
	}
	if err := s.ValidateName(wf.Name, wf.ID); err != nil {
		return err
	}
	if wf.Defaults != nil {
		cp := *wf.Defaults
		var old []models.WorkspaceVariable
		if existing.Defaults != nil {
			old = existing.Defaults.Variables
		}
		vars, err := workspace.MergeVars(old, cp.Variables)
		if err != nil {
			return err
		}
		cp.Variables = vars
		if cp.Repos, err = s.BoundRepos(cp.Repos); err != nil {
			return err
		}
		wf.Defaults = &cp
	}
	wf.CreatedAt = existing.CreatedAt
	wf.LastRunAt = existing.LastRunAt
	wf.Version = existing.Version
	wf.PublishedVersion = existing.PublishedVersion

	contentChanged := !GraphsEqual(wf.Graph, existing.Graph) ||
		wf.Name != existing.Name ||
		wf.Description != existing.Description
	settingsChanged := !reflect.DeepEqual(wf.Defaults, existing.Defaults) || wf.NeedsRepo != existing.NeedsRepo ||
		wf.ShowOnHome != existing.ShowOnHome
	if !contentChanged && !settingsChanged {
		// True no-op: skip DB write so GORM does not bump UpdatedAt.
		wf.UpdatedAt = existing.UpdatedAt
		return nil
	}
	if contentChanged {
		if err := s.validateGraph(wf); err != nil {
			return err
		}
	}
	wf.UpdatedAt = time.Now()
	if !contentChanged {
		return s.store.SaveHead(wf)
	}
	return s.store.InTransaction(func(tx *store.Store) error {
		return tx.AppendVersion(wf, source, nil)
	})
}

func (s *Service) createWorkflow(wf *api.Definition, source api.VersionSource) error {
	if wf.Defaults != nil {
		cp := *wf.Defaults
		vars, err := workspace.SanitizeVars(cp.Variables)
		if err != nil {
			return err
		}
		cp.Variables = vars
		if cp.Repos, err = s.BoundRepos(cp.Repos); err != nil {
			return err
		}
		wf.Defaults = &cp
	}
	wf.CreatedAt = time.Now()
	wf.UpdatedAt = wf.CreatedAt
	if err := s.ValidateName(wf.Name, wf.ID); err != nil {
		return err
	}
	if err := s.validateGraph(wf); err != nil {
		return err
	}
	// Create always starts hidden on Home (plan g1.3).
	wf.ShowOnHome = false
	return s.store.InTransaction(func(tx *store.Store) error {
		return tx.CreateWithHead(wf, source)
	})
}

// UpdateShowOnHome persists only the Home-visibility flag.
// It loads the current row and never touches Graph / Version, so a list-row
// inline toggle cannot roll back a newer editor graph (plan g1.2).
func (s *Service) UpdateShowOnHome(id string, show bool) (api.Definition, error) {
	wf, err := s.store.Head(id)
	if err != nil {
		return wf, api.ErrWorkflowNotFound
	}
	if wf.ShowOnHome == show {
		return wf, nil
	}
	wf.ShowOnHome = show
	wf.UpdatedAt = time.Now()
	if err := s.store.SaveHead(&wf); err != nil {
		return wf, err
	}
	return wf, nil
}

// Publish marks the latest saved version as the one /v1 API runs execute and
// stamps its PublishedAt. Publishing an already-published head is a no-op.
func (s *Service) Publish(id string) (api.Definition, error) {
	wf, err := s.store.Head(id)
	if err != nil {
		return wf, api.ErrWorkflowNotFound
	}
	if err := wf.Graph.ValidateElements(); err != nil {
		return wf, err
	}
	if wf.PublishedVersion == wf.Version {
		return wf, nil
	}
	// A published version must be a structurally valid, runnable workflow.
	if err := wf.Graph.Validate(); err != nil {
		return wf, err
	}
	if err := s.validateGraph(&wf); err != nil {
		return wf, err
	}
	now := time.Now()
	err = s.store.Publish(wf.ID, wf.Version, now)
	if err != nil {
		return wf, err
	}
	wf.PublishedVersion = wf.Version
	return wf, nil
}

func (s *Service) Versions(id string) []api.Version { return s.store.Versions(id) }

// VersionGraph returns the graph of any stored version.
func (s *Service) VersionGraph(id string, version int) (workflowgraph.Graph, error) {
	snap, err := s.store.Version(id, version)
	if err != nil {
		return workflowgraph.Graph{}, api.ErrWorkflowVersionNotFound
	}
	return snap.Graph, nil
}

// PublishedSnapshot returns the version row PublishedVersion points at.
// ok is false when the workflow was never published or that row is missing.
func (s *Service) PublishedSnapshot(wf api.Definition) (api.Version, bool) {
	if s == nil || wf.ID == "" || wf.PublishedVersion <= 0 {
		return api.Version{}, false
	}
	snap, err := s.store.Version(wf.ID, wf.PublishedVersion)
	if err != nil {
		return api.Version{}, false
	}
	return snap, true
}

func (s *Service) PublishedSnapshots(heads []api.Definition) map[string]api.Version {
	if s == nil || len(heads) == 0 {
		return map[string]api.Version{}
	}
	return s.store.PublishedSnapshots(heads)
}

// Restore appends a new head version (Source=restore, RestoredFrom=version)
// carrying vN's graph, name and description. History is never rewritten.
// Restoring content identical to the head is a no-op.
func (s *Service) Restore(id string, version int) (api.Definition, error) {
	wf, err := s.store.Head(id)
	if err != nil {
		return wf, api.ErrWorkflowNotFound
	}
	snap, err := s.store.Version(id, version)
	if err != nil {
		return wf, api.ErrWorkflowVersionNotFound
	}
	if err := snap.Graph.ValidateElements(); err != nil {
		return wf, err
	}
	name := snap.Name
	if strings.TrimSpace(name) == "" {
		name = wf.Name
	}
	if GraphsEqual(snap.Graph, wf.Graph) && name == wf.Name && snap.Description == wf.Description {
		return wf, nil
	}
	if name != wf.Name {
		if err := s.ValidateName(name, wf.ID); err != nil {
			return wf, err
		}
	}
	wf.Graph = snap.Graph
	wf.Name = name
	wf.Description = snap.Description
	wf.UpdatedAt = time.Now()
	from := version
	err = s.store.InTransaction(func(tx *store.Store) error {
		return tx.AppendVersion(&wf, api.VersionSourceRestore, &from)
	})
	return wf, err
}

// renameAgentProfileRefsFailHook, when non-nil, is invoked inside
// RenameAgentProfileRefs before persisting. Tests use it to simulate write
// failure so RenameAgent can verify Skill/chat/Org rollback.
var renameAgentProfileRefsFailHook func() error

// SetRenameAgentProfileRefsFailHookForTest injects a persist failure for tests.
// The returned function clears the hook; call it from t.Cleanup.
func SetRenameAgentProfileRefsFailHookForTest(fn func() error) func() {
	renameAgentProfileRefsFailHook = fn
	return func() { renameAgentProfileRefsFailHook = nil }
}

// RenameAgentProfileRefs rewrites nodes[].config.agent_profile from oldName to
// newName across WorkflowDef and WorkflowVersion graphs. Matching is exact
// string equality (no substring replace). Persistence keeps Version and
// PublishedVersion unchanged — it does not go through Save's versioning path.
// Run.Graph is never touched. Returns the number of distinct WorkflowDef IDs
// that had at least one Def or Version graph rewritten.
func (s *Service) RenameAgentProfileRefs(oldName, newName string) (int, error) {
	oldName = strings.TrimSpace(oldName)
	newName = strings.TrimSpace(newName)
	if oldName == "" || newName == "" || oldName == newName {
		return 0, nil
	}
	var count int
	err := s.store.InTransaction(func(tx *store.Store) error {
		n, err := (&Service{store: tx}).renameAgentProfileRefsTx(oldName, newName)
		count = n
		return err
	})
	return count, err
}

func (s *Service) renameAgentProfileRefsTx(oldName, newName string) (int, error) {
	if renameAgentProfileRefsFailHook != nil {
		if err := renameAgentProfileRefsFailHook(); err != nil {
			return 0, err
		}
	}

	pattern := "%" + oldName + "%"
	affected := map[string]struct{}{}

	defs, err := s.store.FindAgentDefinitions(pattern)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	for i := range defs {
		wf := &defs[i]
		if !renameAgentProfileInGraph(&wf.Graph, oldName, newName) {
			continue
		}
		wf.UpdatedAt = now
		// Save the loaded row as-is so Version/PublishedVersion are preserved.
		if err := s.store.SaveHead(wf); err != nil {
			return 0, err
		}
		affected[wf.ID] = struct{}{}
	}

	versions, err := s.store.FindAgentVersions(pattern)
	if err != nil {
		return 0, err
	}
	for i := range versions {
		snap := &versions[i]
		if !renameAgentProfileInGraph(&snap.Graph, oldName, newName) {
			continue
		}
		if err := s.store.SaveVersion(snap); err != nil {
			return 0, err
		}
		affected[snap.WorkflowID] = struct{}{}
	}
	return len(affected), nil
}

// renameAgentProfileInGraph replaces config.agent_profile values that exactly
// equal oldName with newName. Returns whether any node was changed.
func renameAgentProfileInGraph(g *workflowgraph.Graph, oldName, newName string) bool {
	if g == nil {
		return false
	}
	changed := false
	for i := range g.Nodes {
		cfg := g.Nodes[i].Config
		if cfg == nil {
			continue
		}
		if models.AgentProfile(cfg) != oldName {
			continue
		}
		models.SetAgentProfile(cfg, newName)
		changed = true
	}
	return changed
}

func (s *Service) Delete(id string) error {
	if s.remove == nil {
		return errors.New("workflow removal is not configured")
	}
	return s.remove(context.Background(), id)
}

// prepareWorkflowGraph validates the override and keeps run-only language
// snapshots out of definitions and their version history.
func prepareWorkflowGraph(graph *workflowgraph.Graph) error {
	if err := graph.ValidateElements(); err != nil {
		return err
	}
	if _, err := lang.Parse(graph.Language); err != nil {
		return apperr.Wrap(api.ErrInvalidWorkflowLanguage, http.StatusBadRequest, apperr.WorkflowLanguageInvalid, err.Error(), map[string]any{"language": graph.Language})
	}
	graph.Nodes = slices.Clone(graph.Nodes)
	for i := range graph.Nodes {
		graph.Nodes[i].Language = ""
	}
	return nil
}

// validateGraph rejects unknown node types and missing agent_profile refs.
func (s *Service) validateGraph(wf *api.Definition) error {
	if s == nil || wf == nil {
		return nil
	}
	if err := s.validateNodes(&wf.Graph); err != nil {
		return err
	}
	if s.skills == nil {
		return nil
	}
	return ValidateAgentProfiles(s.skills, wf.Graph)
}

// ValidateAgentProfiles rejects non-empty agent_profile refs whose Agent does
// not exist. Empty agent_profile is skipped.
func ValidateAgentProfiles(skills agentapi.Getter, g workflowgraph.Graph) error {
	if skills == nil {
		return nil
	}
	var bad []string
	for _, n := range g.Nodes {
		if n.Config == nil {
			continue
		}
		profile := models.AgentProfile(n.Config)
		if profile == "" {
			continue
		}
		label := strings.TrimSpace(n.Label)
		if label == "" {
			label = n.ID
		}
		if _, ok := skills.Get(profile); !ok {
			bad = append(bad, label+" → "+profile)
		}
	}
	if len(bad) == 0 {
		return nil
	}
	return apperr.New(http.StatusBadRequest, apperr.WorkflowAgentsDeleted, "these nodes use deleted Agents: "+strings.Join(bad, ", "), map[string]any{"agents": bad})
}

func (s *Service) Catalog() []api.Definition { return s.store.Catalog() }
