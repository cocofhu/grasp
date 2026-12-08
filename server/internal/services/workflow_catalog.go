package services

import (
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
	"github.com/cocofhu/grasp/internal/nodereg"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/workflow/keyowner"
	"github.com/cocofhu/grasp/internal/workspace"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	// ErrEmptyWorkflowName is returned when a workflow name is blank or whitespace-only.
	ErrEmptyWorkflowName = apperr.New(http.StatusBadRequest, apperr.WorkflowNameRequired, "enter a name", nil)
	// ErrWorkflowNameExists is returned when another workflow already uses the name.
	ErrWorkflowNameExists = apperr.New(http.StatusConflict, apperr.WorkflowNameExists, "a workflow with this name already exists", nil)
	// ErrWorkflowNotFound is returned when the requested workflow does not exist.
	ErrWorkflowNotFound = keyowner.ErrNotFound
	// ErrInvalidWorkflowLanguage is returned for unsupported workflow languages.
	ErrInvalidWorkflowLanguage = errors.New("invalid workflow language")
)

// WorkflowService manages workflow definitions, versions, and publishing.
type WorkflowService struct {
	db       *gorm.DB
	skills   AgentGetter
	projects projectapi.Existence
}

// NewWorkflowService builds the service.
func NewWorkflowService(db *gorm.DB, projects projectapi.Existence) *WorkflowService {
	return &WorkflowService{db: db, projects: projects}
}

// SetAgents wires the Agent catalog used by agent_profile validation.
func (s *WorkflowService) SetAgents(skills AgentGetter) { s.skills = skills }

// List returns all workflow definitions.
func (s *WorkflowService) List() []models.WorkflowDef {
	var wfs []models.WorkflowDef
	s.db.Order("updated_at desc").Find(&wfs)
	return wfs
}

// Get returns one workflow definition with its graph.
func (s *WorkflowService) Get(id string) (models.WorkflowDef, bool) {
	var wf models.WorkflowDef
	if err := s.db.First(&wf, "id = ?", id).Error; err != nil {
		return models.WorkflowDef{}, false
	}
	return wf, true
}

// NameExists reports whether any workflow (excluding excludeID when non-empty)
// uses name with exact string equality (case-sensitive).
func (s *WorkflowService) NameExists(name, excludeID string) bool {
	var count int64
	q := s.db.Model(&models.WorkflowDef{}).Where("name = ?", name)
	if excludeID != "" {
		q = q.Where("id != ?", excludeID)
	}
	q.Count(&count)
	return count > 0
}

func (s *WorkflowService) validateWorkflowName(name, excludeID string) error {
	if strings.TrimSpace(name) == "" {
		return ErrEmptyWorkflowName
	}
	if s.NameExists(name, excludeID) {
		return ErrWorkflowNameExists
	}
	return nil
}

func (s *WorkflowService) listNames() []string {
	var names []string
	s.db.Model(&models.WorkflowDef{}).Pluck("name", &names)
	return names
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
func (s *WorkflowService) CopyPreview(l lang.Tag, id string) (suggestedName, sourceName, sourceID string, err error) {
	src, ok := s.Get(id)
	if !ok {
		return "", "", "", ErrWorkflowNotFound
	}
	return SuggestCopyName(l, src.Name, s.listNames()), src.Name, src.ID, nil
}

func deepCopyGraph(g models.Graph) (models.Graph, error) {
	b, err := json.Marshal(g)
	if err != nil {
		return models.Graph{}, err
	}
	var out models.Graph
	if err := json.Unmarshal(b, &out); err != nil {
		return models.Graph{}, err
	}
	return out, nil
}

// Copy creates a draft v1 clone of the source workflow's editable definition.
// Run records and version history are not copied.
func (s *WorkflowService) Copy(sourceID, name string) (models.WorkflowDef, error) {
	var newWF models.WorkflowDef
	err := s.db.Transaction(func(tx *gorm.DB) error {
		svc := &WorkflowService{db: tx}
		src, ok := svc.Get(sourceID)
		if !ok {
			return ErrWorkflowNotFound
		}
		if err := svc.validateWorkflowName(name, ""); err != nil {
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
		newWF = models.WorkflowDef{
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
		return createWorkflowWithHead(tx, &newWF, models.VersionSourceSave)
	})
	return newWF, err
}

// createWorkflowWithHead inserts a new definition plus its v1 version row.
func createWorkflowWithHead(tx *gorm.DB, wf *models.WorkflowDef, source models.VersionSource) error {
	wf.Version = 1
	wf.PublishedVersion = 0
	if err := tx.Create(wf).Error; err != nil {
		return err
	}
	return tx.Create(newVersionRow(wf, source, nil, wf.UpdatedAt)).Error
}

func newVersionRow(wf *models.WorkflowDef, source models.VersionSource, restoredFrom *int, at time.Time) *models.WorkflowVersion {
	return &models.WorkflowVersion{
		WorkflowID:   wf.ID,
		Version:      wf.Version,
		Graph:        wf.Graph,
		Name:         wf.Name,
		Description:  wf.Description,
		NodeCount:    len(wf.Graph.Nodes),
		Source:       source,
		RestoredFrom: restoredFrom,
		CreatedAt:    at,
	}
}

// boundRepos trims and dedupes the bound repositories and checks each exists.
func (s *WorkflowService) boundRepos(in []models.RepoChoice) ([]models.RepoChoice, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]models.RepoChoice, 0, len(in))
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
		out = append(out, models.RepoChoice{ProjectID: id, Branch: branch})
	}
	return out, nil
}

// Save creates or updates a workflow definition from the editor (Source=save).
func (s *WorkflowService) Save(wf *models.WorkflowDef) error {
	return s.SaveAs(wf, models.VersionSourceSave)
}

// SaveAs creates or updates a workflow definition. Create stores v1. On update,
// identical graph/name/description is a version no-op (non-versioned settings
// such as NeedsRepo / ShowOnHome still persist); any content
// change appends Version+1 with the given source in one transaction.
// The incoming Version/PublishedVersion are ignored: the service owns them.
func (s *WorkflowService) SaveAs(wf *models.WorkflowDef, source models.VersionSource) error {
	if err := prepareWorkflowGraph(&wf.Graph); err != nil {
		return err
	}
	var existing models.WorkflowDef
	if err := s.db.First(&existing, "id = ?", wf.ID).Error; err != nil {
		if wf.Defaults != nil {
			cp := *wf.Defaults
			vars, err := workspace.SanitizeVars(cp.Variables)
			if err != nil {
				return err
			}
			cp.Variables = vars
			if cp.Repos, err = s.boundRepos(cp.Repos); err != nil {
				return err
			}
			wf.Defaults = &cp
		}
		wf.CreatedAt = time.Now()
		wf.UpdatedAt = wf.CreatedAt
		if err := s.validateWorkflowName(wf.Name, wf.ID); err != nil {
			return err
		}
		if err := s.validateGraph(wf); err != nil {
			return err
		}
		// Create always starts hidden on Home (plan g1.3).
		wf.ShowOnHome = false
		return s.db.Transaction(func(tx *gorm.DB) error {
			return createWorkflowWithHead(tx, wf, source)
		})
	}
	if wf.Defaults == nil {
		wf.Defaults = existing.Defaults
	}
	if err := s.validateWorkflowName(wf.Name, wf.ID); err != nil {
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
		if cp.Repos, err = s.boundRepos(cp.Repos); err != nil {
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
		return s.db.Save(wf).Error
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		return appendVersion(tx, wf, source, nil)
	})
}

// appendVersion bumps wf.Version, persists the def and the new version row,
// then prunes old unpinned versions.
func appendVersion(tx *gorm.DB, wf *models.WorkflowDef, source models.VersionSource, restoredFrom *int) error {
	var maxV int
	if err := tx.Model(&models.WorkflowVersion{}).Where("workflow_id = ?", wf.ID).
		Select("COALESCE(MAX(version), 0)").Scan(&maxV).Error; err != nil {
		return err
	}
	if maxV < wf.Version {
		maxV = wf.Version
	}
	wf.Version = maxV + 1
	if err := tx.Save(wf).Error; err != nil {
		return err
	}
	if err := tx.Create(newVersionRow(wf, source, restoredFrom, wf.UpdatedAt)).Error; err != nil {
		return err
	}
	return pruneWorkflowVersions(tx, wf.ID, wf.Version)
}

// MaxUnpinnedWorkflowVersions caps unpublished, run-unreferenced versions kept
// per workflow. Published and run-referenced versions are always kept.
const MaxUnpinnedWorkflowVersions = 200

func pruneWorkflowVersions(tx *gorm.DB, workflowID string, head int) error {
	var candidates []int
	if err := tx.Model(&models.WorkflowVersion{}).
		Where("workflow_id = ? AND published_at IS NULL AND version <> ?", workflowID, head).
		Where("version NOT IN (?)", tx.Model(&models.Run{}).Select("workflow_version").Where("workflow_id = ?", workflowID)).
		Order("version desc").Pluck("version", &candidates).Error; err != nil {
		return err
	}
	if len(candidates) <= MaxUnpinnedWorkflowVersions {
		return nil
	}
	return tx.Where("workflow_id = ? AND version IN ?", workflowID, candidates[MaxUnpinnedWorkflowVersions:]).
		Delete(&models.WorkflowVersion{}).Error
}

// UpdateShowOnHome persists only the Home-visibility flag.
// It loads the current row and never touches Graph / Version, so a list-row
// inline toggle cannot roll back a newer editor graph (plan g1.2).
func (s *WorkflowService) UpdateShowOnHome(id string, show bool) (models.WorkflowDef, error) {
	var wf models.WorkflowDef
	if err := s.db.First(&wf, "id = ?", id).Error; err != nil {
		return wf, ErrWorkflowNotFound
	}
	if wf.ShowOnHome == show {
		return wf, nil
	}
	wf.ShowOnHome = show
	wf.UpdatedAt = time.Now()
	if err := s.db.Save(&wf).Error; err != nil {
		return wf, err
	}
	return wf, nil
}

// ErrWorkflowVersionNotFound is returned when a requested version row is missing.
var ErrWorkflowVersionNotFound = errors.New("version not found")

// Publish marks the latest saved version as the one /v1 API runs execute and
// stamps its PublishedAt. Publishing an already-published head is a no-op.
func (s *WorkflowService) Publish(id string) (models.WorkflowDef, error) {
	var wf models.WorkflowDef
	if err := s.db.First(&wf, "id = ?", id).Error; err != nil {
		return wf, ErrWorkflowNotFound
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
	err := s.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&models.WorkflowVersion{}).
			Where("workflow_id = ? AND version = ?", wf.ID, wf.Version).
			Update("published_at", now)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrWorkflowVersionNotFound
		}
		return tx.Model(&models.WorkflowDef{}).Where("id = ?", wf.ID).
			UpdateColumn("published_version", wf.Version).Error
	})
	if err != nil {
		return wf, err
	}
	wf.PublishedVersion = wf.Version
	return wf, nil
}

// Versions lists version metadata for a workflow, newest first (no graphs).
func (s *WorkflowService) Versions(id string) []models.WorkflowVersion {
	var vs []models.WorkflowVersion
	s.db.Omit("graph").Where("workflow_id = ?", id).Order("version desc").Find(&vs)
	return vs
}

// VersionGraph returns the graph of any stored version.
func (s *WorkflowService) VersionGraph(id string, version int) (models.Graph, error) {
	var snap models.WorkflowVersion
	if err := s.db.Where("workflow_id = ? AND version = ?", id, version).First(&snap).Error; err != nil {
		return models.Graph{}, ErrWorkflowVersionNotFound
	}
	return snap.Graph, nil
}

// PublishedSnapshot returns the version row PublishedVersion points at.
// ok is false when the workflow was never published or that row is missing.
func (s *WorkflowService) PublishedSnapshot(wf models.WorkflowDef) (models.WorkflowVersion, bool) {
	if s == nil || wf.ID == "" || wf.PublishedVersion <= 0 {
		return models.WorkflowVersion{}, false
	}
	var snap models.WorkflowVersion
	if err := s.db.Where("workflow_id = ? AND version = ?", wf.ID, wf.PublishedVersion).First(&snap).Error; err != nil {
		return models.WorkflowVersion{}, false
	}
	return snap, true
}

// PublishedSnapshots loads the published version row for each workflow whose
// PublishedVersion is greater than 0. Workflows with a missing row are omitted.
func (s *WorkflowService) PublishedSnapshots(wfs []models.WorkflowDef) map[string]models.WorkflowVersion {
	out := map[string]models.WorkflowVersion{}
	if s == nil || len(wfs) == 0 {
		return out
	}
	var q *gorm.DB
	n := 0
	for _, wf := range wfs {
		if wf.ID == "" || wf.PublishedVersion <= 0 {
			continue
		}
		if n == 0 {
			q = s.db.Where("workflow_id = ? AND version = ?", wf.ID, wf.PublishedVersion)
		} else {
			q = q.Or("workflow_id = ? AND version = ?", wf.ID, wf.PublishedVersion)
		}
		n++
	}
	if n == 0 {
		return out
	}
	var snaps []models.WorkflowVersion
	if err := q.Find(&snaps).Error; err != nil {
		return out
	}
	for _, snap := range snaps {
		out[snap.WorkflowID] = snap
	}
	return out
}

// Restore appends a new head version (Source=restore, RestoredFrom=version)
// carrying vN's graph, name and description. History is never rewritten.
// Restoring content identical to the head is a no-op.
func (s *WorkflowService) Restore(id string, version int) (models.WorkflowDef, error) {
	var wf models.WorkflowDef
	if err := s.db.First(&wf, "id = ?", id).Error; err != nil {
		return wf, ErrWorkflowNotFound
	}
	var snap models.WorkflowVersion
	if err := s.db.Where("workflow_id = ? AND version = ?", id, version).First(&snap).Error; err != nil {
		return wf, ErrWorkflowVersionNotFound
	}
	name := snap.Name
	if strings.TrimSpace(name) == "" {
		name = wf.Name
	}
	if GraphsEqual(snap.Graph, wf.Graph) && name == wf.Name && snap.Description == wf.Description {
		return wf, nil
	}
	if name != wf.Name {
		if err := s.validateWorkflowName(name, wf.ID); err != nil {
			return wf, err
		}
	}
	wf.Graph = snap.Graph
	wf.Name = name
	wf.Description = snap.Description
	wf.UpdatedAt = time.Now()
	from := version
	err := s.db.Transaction(func(tx *gorm.DB) error {
		return appendVersion(tx, &wf, models.VersionSourceRestore, &from)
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
func (s *WorkflowService) RenameAgentProfileRefs(oldName, newName string) (int, error) {
	oldName = strings.TrimSpace(oldName)
	newName = strings.TrimSpace(newName)
	if oldName == "" || newName == "" || oldName == newName {
		return 0, nil
	}
	var count int
	err := s.db.Transaction(func(tx *gorm.DB) error {
		n, err := (&WorkflowService{db: tx}).renameAgentProfileRefsTx(oldName, newName)
		count = n
		return err
	})
	return count, err
}

func (s *WorkflowService) renameAgentProfileRefsTx(oldName, newName string) (int, error) {
	if renameAgentProfileRefsFailHook != nil {
		if err := renameAgentProfileRefsFailHook(); err != nil {
			return 0, err
		}
	}

	pattern := "%" + oldName + "%"
	affected := map[string]struct{}{}

	var defs []models.WorkflowDef
	if err := s.db.Where("graph LIKE ?", pattern).Find(&defs).Error; err != nil {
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
		if err := s.db.Save(wf).Error; err != nil {
			return 0, err
		}
		affected[wf.ID] = struct{}{}
	}

	var versions []models.WorkflowVersion
	if err := s.db.Where("graph LIKE ?", pattern).Find(&versions).Error; err != nil {
		return 0, err
	}
	for i := range versions {
		snap := &versions[i]
		if !renameAgentProfileInGraph(&snap.Graph, oldName, newName) {
			continue
		}
		if err := s.db.Save(snap).Error; err != nil {
			return 0, err
		}
		affected[snap.WorkflowID] = struct{}{}
	}
	return len(affected), nil
}

// renameAgentProfileInGraph replaces config.agent_profile values that exactly
// equal oldName with newName. Returns whether any node was changed.
func renameAgentProfileInGraph(g *models.Graph, oldName, newName string) bool {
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

// Delete removes a workflow definition along with its version history and
// every run it spawned (and that run's dependent records). Runs
// are cascaded because they are meaningless without their workflow.
func (s *WorkflowService) Delete(id string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var runIDs []string
		if err := tx.Model(&models.Run{}).Where("workflow_id = ?", id).Pluck("id", &runIDs).Error; err != nil {
			return err
		}
		if len(runIDs) > 0 {
			for _, m := range []any{&models.StateRun{}, &models.RunVariable{}, &models.Artifact{}, &models.Gate{}, &models.ReactConversation{}} {
				if err := tx.Where("run_id IN ?", runIDs).Delete(m).Error; err != nil {
					return err
				}
			}
			if err := tx.Where("workflow_id = ?", id).Delete(&models.Run{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("workflow_id = ?", id).Delete(&models.WorkflowVersion{}).Error; err != nil {
			return err
		}
		return tx.Delete(&models.WorkflowDef{}, "id = ?", id).Error
	})
}

// prepareWorkflowGraph validates the override and keeps run-only language
// snapshots out of definitions and their version history.
func prepareWorkflowGraph(graph *models.Graph) error {
	if _, err := lang.Parse(graph.Language); err != nil {
		return apperr.Wrap(ErrInvalidWorkflowLanguage, http.StatusBadRequest, apperr.WorkflowLanguageInvalid, err.Error(), map[string]any{"language": graph.Language})
	}
	graph.Nodes = slices.Clone(graph.Nodes)
	for i := range graph.Nodes {
		graph.Nodes[i].Language = ""
	}
	return nil
}

// validateGraph rejects unknown node types and missing agent_profile refs.
func (s *WorkflowService) validateGraph(wf *models.WorkflowDef) error {
	if s == nil || wf == nil {
		return nil
	}
	if err := nodereg.ValidateNodeTypes(&wf.Graph); err != nil {
		return err
	}
	if s.skills == nil {
		return nil
	}
	return ValidateAgentProfiles(s.skills, wf.Graph)
}

// AgentGetter looks up an Agent by name (AgentService.Get).
type AgentGetter interface {
	Get(name string) (agentapi.Agent, bool)
}

// ValidateAgentProfiles rejects non-empty agent_profile refs whose Agent does
// not exist. Empty agent_profile is skipped.
func ValidateAgentProfiles(skills AgentGetter, g models.Graph) error {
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

// Catalog reads navigation metadata without graph bodies.
func (s *WorkflowService) Catalog() []models.WorkflowDef {
	var rows []models.WorkflowDef
	s.db.Select("id", "name", "description", "version", "published_version", "needs_repo", "show_on_home", "updated_at", "last_run_at").Order("updated_at desc, id asc").Find(&rows)
	return rows
}
