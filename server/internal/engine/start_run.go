package engine

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cocofhu/grasp/internal/runtime"

	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

// StartRun creates a run pinned to an immutable snapshot of the workflow's
// current graph (Run.Graph) and launches asynchronous execution from the start
// node. The snapshot makes historical runs immune to later edits / deletion of
// the live workflow definition. Priority defaults to normal.
func (e *Engine) StartRun(workflowID string, inputs map[string]any, trigger string) (*models.Run, error) {
	return e.StartRunWithPriority(workflowID, inputs, trigger, "", nil, nil)
}

// StartRunWithPriority is like StartRun but accepts a priority label
// (high|normal|low). Empty string defaults to normal; invalid values error.
// tags and env are optional (nil/empty = none).
// env is validated then snapshotted onto Run.SandboxEnv (immutable after start).
func (e *Engine) StartRunWithPriority(workflowID string, inputs map[string]any, trigger, priorityLabel string, tags []string, env []models.EnvEntry) (*models.Run, error) {
	return e.StartRunWithTitle(workflowID, inputs, trigger, priorityLabel, tags, env, "")
}

// StartRunWithTitle is StartRunWithPriority plus an optional title override.
// Trimmed empty titles still fall back to computeRunTitle; non-empty titles
// are clipped to 80 runes.
func (e *Engine) StartRunWithTitle(workflowID string, inputs map[string]any, trigger, priorityLabel string, tags []string, env []models.EnvEntry, title string) (*models.Run, error) {
	return e.StartRunWithFirstMessage(workflowID, inputs, trigger, priorityLabel, tags, env, title, nil, LaunchChoice{})
}

// StartRunWithFirstMessage is StartRunWithTitle plus the launcher's opening
// message (text + attachments). The engine delivers it into the first approve
// node's sandbox as soon as that node parks, so the caller can navigate away
// immediately instead of polling for the pause and sending the message itself.
func (e *Engine) StartRunWithFirstMessage(workflowID string, inputs map[string]any, trigger, priorityLabel string, tags []string, env []models.EnvEntry, title string, firstMessage *models.CompositeText, launch LaunchChoice) (*models.Run, error) {
	if e.IsHalted() {
		return nil, errServerHalting
	}
	pri, err := models.ParsePriorityLabel(priorityLabel)
	if err != nil {
		return nil, err
	}
	def, err := e.workflows.Head(workflowID)
	if err != nil {
		return nil, fmt.Errorf("workflow not found: %w", err)
	}
	// def.Graph is the latest saved version (def.Version); the run freezes its
	// own copy into Run.Graph.
	return e.startRun(def, def.Graph, inputs, trigger, pri, tags, env, title, firstMessage, launch)
}

// publishedSnapshot loads the head and the WorkflowVersion row numbered
// PublishedVersion. The returned def.Version is that published number so the
// run pins to the snapshot. The head name is left unchanged.
func (e *Engine) publishedSnapshot(workflowID string) (workflowapi.Definition, workflowapi.Version, error) {
	def, err := e.workflows.Head(workflowID)
	if err != nil {
		return def, workflowapi.Version{}, fmt.Errorf("workflow not found: %w", err)
	}
	if def.PublishedVersion == 0 {
		return def, workflowapi.Version{}, apperr.New(http.StatusBadRequest, apperr.WorkflowNotPublished, "workflow not published", nil)
	}
	snap, err := e.workflows.Version(def.ID, def.PublishedVersion)
	if err != nil {
		return def, workflowapi.Version{}, fmt.Errorf("published version not found: %w", err)
	}
	def.Version = def.PublishedVersion
	return def, snap, nil
}

// StartRunFromPublished creates a run from the WorkflowVersion numbered
// def.PublishedVersion. Empty trigger defaults to api; explicit values must be
// whitelist codes (manual|api). Used exclusively by /v1 external API.
// Priority is always normal (non-UI paths cannot set priority this period).
func (e *Engine) StartRunFromPublished(workflowID string, inputs map[string]any, trigger string, tags []string, env []models.EnvEntry, owner ...string) (*models.Run, error) {
	if e.IsHalted() {
		return nil, errServerHalting
	}
	resolved, err := models.ResolveTrigger(trigger, models.TriggerAPI)
	if err != nil {
		return nil, err
	}
	def, snap, err := e.publishedSnapshot(workflowID)
	if err != nil {
		return nil, err
	}
	var launch LaunchChoice
	if len(owner) != 0 {
		launch.Owner = owner[0]
	}
	return e.startRun(def, snap.Graph, inputs, resolved, models.PriorityNormal, tags, env, "", nil, launch)
}

// StartRunFromPublishedWithFirstMessage runs the same published snapshot as
// StartRunFromPublished, and also accepts the home page's priority, title, and
// opening message. trigger is the caller's already-resolved value.
// A non-blank snapshot name is copied onto the run so it is not labeled with
// a newer draft head.
func (e *Engine) StartRunFromPublishedWithFirstMessage(workflowID string, inputs map[string]any, trigger, priorityLabel string, tags []string, env []models.EnvEntry, title string, firstMessage *models.CompositeText, launch LaunchChoice) (*models.Run, error) {
	if e.IsHalted() {
		return nil, errServerHalting
	}
	pri, err := models.ParsePriorityLabel(priorityLabel)
	if err != nil {
		return nil, err
	}
	def, snap, err := e.publishedSnapshot(workflowID)
	if err != nil {
		return nil, err
	}
	if name := strings.TrimSpace(snap.Name); name != "" {
		def.Name = name
	}
	return e.startRun(def, snap.Graph, inputs, trigger, pri, tags, env, title, firstMessage, launch)
}

func (e *Engine) startRun(def workflowapi.Definition, graph models.Graph, inputs map[string]any, trigger string, priority int, tags []string, env []models.EnvEntry, titleOverride string, firstMessage *models.CompositeText, launch LaunchChoice) (*models.Run, error) {

	if err := graph.Validate(); err != nil {
		return nil, err
	}
	if err := nodereg.ValidateNodeTypes(&graph); err != nil {
		return nil, err
	}
	graph.Nodes = append([]models.Node(nil), graph.Nodes...)
	if err := e.snapshotCaps(&graph); err != nil {
		return nil, err
	}
	storedLaunch, err := e.normalizeLaunchModel(&graph, launch)
	if err != nil {
		return nil, err
	}
	if !models.ValidPriorityInt(priority) {
		priority = models.PriorityNormal
	}

	sandboxEnv, err := runtime.ValidateRunSandboxEnv(env)
	if err != nil {
		return nil, err
	}
	repos, err := e.snapshotRunRepos(def, launch.Repos)
	if err != nil {
		return nil, err
	}

	runID := "run-" + uuid.NewString()[:8]
	if inputs == nil {
		inputs = map[string]any{}
	}
	// Externalize composite launch images before any DB write (runs.inputs + vars).
	inputs, err = blob.IngestCompositeInputs(context.Background(), e.blobs, inputs)
	if err != nil {
		return nil, fmt.Errorf("ingest launch attachments: %w", err)
	}
	// Resolve the live value of every global variable: workflow defaults first,
	// then Graph.Variables + launcher-submitted Ask values (latter wins on name).
	var defaultVars []models.WorkspaceVariable
	if e.defaultVarsLookup != nil {
		defaultVars = e.defaultVarsLookup(def.ID)
	}
	seeded, err := resolveStartVars(graph, inputs, defaultVars)
	if err != nil {
		return nil, err
	}
	for i := range seeded {
		nv, ierr := blob.IngestCompositeInputs(context.Background(), e.blobs, map[string]any{seeded[i].Name: seeded[i].Value})
		if ierr != nil {
			return nil, fmt.Errorf("ingest seed %q: %w", seeded[i].Name, ierr)
		}
		seeded[i].Value = nv[seeded[i].Name]
	}
	title := applyRunTitleOverride(computeRunTitle(graph, seeded), titleOverride)

	// Externalize the opening message's images too: it is persisted on the run
	// and replayed into the sandbox later, so inline base64 must not reach DB.
	firstMessage, err = normalizeFirstMessage(context.Background(), e.blobs, firstMessage)
	if err != nil {
		return nil, fmt.Errorf("ingest first message attachments: %w", err)
	}
	if strings.TrimSpace(titleOverride) == "" && firstMessage != nil && firstMessage.Text == "" && len(firstMessage.References) > 0 {
		title = applyRunTitleOverride(title, "@"+firstMessage.References[0].Title)
	}

	run := models.Run{
		ID: runID, WorkflowID: def.ID, WorkflowName: def.Name, WorkflowVersion: def.Version,
		Status: models.RunStatusQueued, Trigger: trigger, Inputs: inputs, Graph: graph, Title: title,
		FirstMessage:   firstMessage,
		LaunchModelSet: storedLaunch.Set, LaunchConfigurationID: storedLaunch.ConfigurationID,
		LaunchModelID: storedLaunch.ModelID, LaunchReasoningEffort: storedLaunch.ReasoningEffort, LaunchServiceTier: storedLaunch.ServiceTier,
		Tags:                    append([]string{}, tags...),
		Priority:                priority,
		SandboxEnv:              sandboxEnv,
		Repos:                   repos,
		WorkspaceChangesEnabled: len(repos) > 0,
		Trace:                   []models.TraceEntry{}, Checkpoints: map[string]map[string]any{},
	}

	run.McpToken = mcp.NewToken()
	e.chooseSessionExecution(&run, launch.Owner)

	if err := e.createQueuedRun(context.Background(), &run, seeded, def.ID, time.Now()); err != nil {
		return nil, err
	}

	start := graph.StartNode()
	if start == nil {
		e.failRun(runID, prompts.RunNoStartNode, nil)
		return &run, fmt.Errorf("workflow has no nodes")
	}
	log.Info().Str("run_id", runID).Str("node_id", start.ID).Int("priority", priority).Msg("run queued")

	e.signalDispatch()
	return &run, nil
}

// createQueuedRun is the Run start unit of work: the run, its variables and the
// workflow's last run time commit together, in that order.
func (e *Engine) createQueuedRun(ctx context.Context, run *models.Run, vars []models.RunVariable, workflowID string, now time.Time) error {
	return e.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(run).Error; err != nil {
			return err
		}
		for _, rv := range vars {
			rv.RunID = run.ID
			if err := tx.Create(&rv).Error; err != nil {
				return err
			}
		}
		return e.workflows.TouchLastRun(database.WithTx(tx.Statement.Context, tx), workflowID, now)
	})
}

// UpdateRunPriority sets the admission priority of a non-terminal run.
// Allowed statuses: queued, running, waiting_human. Terminal runs
// (completed/failed/cancelled) are rejected. Changing priority never
// preempts a running run; it only affects subsequent claim ordering.
func (e *Engine) UpdateRunPriority(runID, priorityLabel string) (*models.Run, error) {
	pri, err := models.ParsePriorityLabel(priorityLabel)
	if err != nil {
		return nil, err
	}
	var run models.Run
	if err := e.db.First(&run, "id = ?", runID).Error; err != nil {
		return nil, fmt.Errorf("run not found")
	}
	switch run.Status {
	case models.RunStatusQueued, models.RunStatusRunning, models.RunStatusWaitingHuman:

	default:
		return nil, fmt.Errorf("cannot change priority of run in status %q", run.Status)
	}
	if err := e.db.Model(&models.Run{}).Where("id = ?", runID).Update("priority", pri).Error; err != nil {
		return nil, err
	}
	run.Priority = pri
	log.Info().Str("run_id", runID).Str("status", string(run.Status)).Int("priority", pri).Msg("run priority updated")
	return &run, nil
}

// UpdateRunTitle replaces a run's display title. Unlike priority, terminal
// runs stay writable. Blank and titles over 80 Unicode code points are
// rejected without truncation and without writing.
func (e *Engine) UpdateRunTitle(runID, title string) (*models.Run, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("title is required")
	}
	if utf8.RuneCountInString(title) > maxRunTitleRunes {
		return nil, fmt.Errorf("title exceeds %d characters", maxRunTitleRunes)
	}
	var run models.Run
	if err := e.db.First(&run, "id = ?", runID).Error; err != nil {
		return nil, fmt.Errorf("run not found")
	}
	if err := e.db.Model(&models.Run{}).Where("id = ?", runID).Update("title", title).Error; err != nil {
		return nil, err
	}
	run.Title = title
	log.Info().Str("run_id", runID).Str("status", string(run.Status)).Msg("run title updated")
	return &run, nil
}

// resolveStartVars computes the initial live value of every declared global
// variable. Workflow default variables are seeded first; Graph.Variables then overlay
// (and Ask vars take submitted values). Required Ask variables must end up
// non-blank. Submitted values are coerced to the variable's type so
// guards/templates see numbers and bools, not strings from the launch form.
// Every variable is persisted under the single {{vars.x}} namespace. The default
// seed alone does not inject values into the container OS environ.
func resolveStartVars(g models.Graph, submitted map[string]any, defaultVars []models.WorkspaceVariable) ([]models.RunVariable, error) {
	byName := make(map[string]models.RunVariable, len(defaultVars)+len(g.Variables))
	order := make([]string, 0, len(defaultVars)+len(g.Variables))
	for _, v := range defaultVars {
		if v.Name == "" {
			continue
		}
		typ := v.Type
		if typ == models.VariableTypeUnset {
			typ = models.VariableTypeString
		}
		byName[v.Name] = models.RunVariable{Name: v.Name, Type: models.RunVariableType(typ), Value: coerceVar(v.Value, typ), Secret: v.Secret}
		order = append(order, v.Name)
	}
	for _, v := range g.Variables {
		if v.Name == "" {
			continue
		}
		val := v.Value
		if v.Ask {
			if sv, ok := submitted[v.Name]; ok && !isBlank(sv) {
				val = sv
			}
			if isBlank(val) && v.Required {
				label := v.Desc
				if label == "" {
					label = v.Name
				}
				return nil, apperr.New(http.StatusBadRequest, apperr.RunInputRequired, "the required input "+label+" is missing", map[string]any{"field": label})
			}
		}
		if _, exists := byName[v.Name]; !exists {
			order = append(order, v.Name)
		}
		// A graph variable overlaying a secret default variable stays
		// secret (masking by name is the conservative choice).
		byName[v.Name] = models.RunVariable{Name: v.Name, Type: models.RunVariableType(v.Type), Value: coerceVar(val, v.Type), Secret: byName[v.Name].Secret}
	}
	out := make([]models.RunVariable, 0, len(order))
	for _, name := range order {
		out = append(out, byName[name])
	}
	return out, nil
}

const maxRunTitleRunes = 80

// applyRunTitleOverride returns the trimmed override (capped at 80 runes)
// when non-empty; otherwise the computed title.
func applyRunTitleOverride(computed, override string) string {
	s := strings.TrimSpace(override)
	if s == "" {
		return computed
	}
	runes := []rune(s)
	if len(runes) > maxRunTitleRunes {
		return string(runes[:maxRunTitleRunes])
	}
	return s
}

// computeRunTitle returns the string title for a run: the coerced value of the
// first ask=true global variable (by Graph.Variables order), or "" if none.
// The graph's Agent languages are already snapshotted.
func computeRunTitle(g models.Graph, seeded []models.RunVariable) string {
	byName := make(map[string]models.RunVariable, len(seeded))
	for _, rv := range seeded {
		byName[rv.Name] = rv
	}
	for _, v := range g.Variables {
		if v.Name == "" || !v.Ask {
			continue
		}
		rv, ok := byName[v.Name]
		if !ok || isBlank(rv.Value) {
			return ""
		}
		if title := varValueToTitleString(g.AgreedLanguage(), rv.Value, v.Type); title != "" {
			return title
		}
	}
	return ""
}

func varValueToTitleString(l lang.Tag, val any, typ models.VariableType) string {
	switch typ {
	case models.VariableTypeBool:
		if b, ok := val.(bool); ok {
			return strconv.FormatBool(b)
		}
	case models.VariableTypeNumber:
		switch val.(type) {
		case float64, int, int64:
			return fmt.Sprint(val)
		}
	case models.VariableTypeUnset, models.VariableTypeString, models.VariableTypeParagraph, models.VariableTypeSelect:
	}
	if models.IsCompositeText(val) {
		ct := models.AsCompositeText(val)
		t := strings.TrimSpace(ct.Text)
		n := len(ct.Images)
		if t != "" && n > 0 {
			return prompts.Text(l, prompts.RunTitleWithImages, prompts.Args{"Text": t, "N": n})
		}
		if n > 0 {
			return prompts.Text(l, prompts.RunTitleImages, prompts.Args{"N": n})
		}
		return t
	}
	s := strings.TrimSpace(fmt.Sprint(val))
	if s == "" || strings.HasPrefix(s, "[") || strings.HasPrefix(s, "{") || strings.HasPrefix(s, "map[") {
		return ""
	}
	return s
}

func isBlank(v any) bool {
	return models.IsBlankVar(v)
}

// coerceVar normalizes a raw value (often a string from the launch form) to the
// variable's declared type so numeric/boolean guards compare correctly.
func coerceVar(v any, t models.VariableType) any {
	switch t {
	case models.VariableTypeNumber:
		switch n := v.(type) {
		case float64:
			return n
		case int:
			return float64(n)
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(n), 64); err == nil {
				return f
			}
		}
	case models.VariableTypeBool:
		switch b := v.(type) {
		case bool:
			return b
		case string:
			return strings.EqualFold(strings.TrimSpace(b), "true")
		}
	case models.VariableTypeString:
		if models.IsCompositeText(v) {
			return v
		}
	case models.VariableTypeUnset, models.VariableTypeParagraph, models.VariableTypeSelect:
	}
	return v
}

// snapshotCaps pins each Agent node's capabilities and language to the run
// graph. Without an Agent catalog (tests), pre-set capabilities are kept.
func (e *Engine) snapshotCaps(g *models.Graph) error {
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if n.Type != models.NodeTypeAgent {
			continue
		}
		if e.skills == nil {
			n.Language = string(lang.Resolve(g.Language, ""))
			continue
		}
		profile := models.AgentProfile(n.Config)
		if profile == "" {
			return apperr.New(http.StatusBadRequest, apperr.NodeAgentUnset, "node "+n.ID+" has no Agent selected", map[string]any{"node": n.ID})
		}
		agent, ok := e.skills.Get(profile)
		if !ok {
			return errNodeAgentMissing(n.ID, profile)
		}
		if agent.Capabilities == nil {
			return apperr.New(http.StatusBadRequest, apperr.AgentNoCapabilities, "Agent "+profile+" declares no capabilities", map[string]any{"agent": profile})
		}
		if err := nodereg.ValidateCapabilities(profile, agent.Capabilities); err != nil {
			return err
		}
		n.Caps = agent.Capabilities.Clone()
		n.Language = string(lang.Resolve(g.Language, agent.Language))
	}
	return nil
}

// refreshReviewFlag re-reads the post-run review switch from the node's Agent
// on every fresh visit, so continued / resumed / looped-back runs follow the
// Agent's current setting. Only Review is refreshed: tools, reads and writes
// stay frozen to the run-start snapshot. The change is persisted on run.Graph
// because reply routing, the inbox and live sync reload the graph from the DB.
func (e *Engine) refreshReviewFlag(c *execCtx, node *models.Node) {
	if e.skills == nil || node == nil || node.Type != models.NodeTypeAgent || node.Caps == nil {
		return
	}
	agent, ok := e.skills.Get(models.AgentProfile(node.Config))
	if !ok || agent.Capabilities == nil {
		return
	}
	want := agent.Capabilities.Review && !node.Caps.Clarify()
	if node.Caps.Review == want {
		return
	}
	log.Info().Str("run_id", c.run.ID).Str("node_id", node.ID).
		Bool("old", node.Caps.Review).Bool("new", want).Msg("review flag refreshed from agent")
	clone := *node.Caps
	clone.Review = want
	node.Caps = &clone
	e.persistNodeReviewFlag(c.run.ID, node.ID, want)
}

// persistNodeReviewFlag writes only this node's Review flag into the stored
// graph. It deliberately re-reads the persisted graph instead of saving
// c.graph: the in-memory graph may hold takeover overlays (Review=true
// clones from applyTakeoverCaps) that must never reach the DB.
func (e *Engine) persistNodeReviewFlag(runID, nodeID string, want bool) {
	var run models.Run
	if err := e.db.Select("id", "graph").First(&run, "id = ?", runID).Error; err != nil {
		return
	}
	n := run.Graph.FindNode(nodeID)
	if n == nil || n.Caps == nil || n.Caps.Review == want {
		return
	}
	n.Caps.Review = want
	logDB(e.db.Model(&models.Run{}).Where("id = ?", runID).Select("graph").
		Updates(&models.Run{Graph: run.Graph}), runID, "refresh review flag")
}

func errNodeAgentMissing(node, agent string) error {
	return apperr.New(http.StatusBadRequest, apperr.NodeAgentMissing, fmt.Sprintf("Agent %s of node %s does not exist", agent, node), map[string]any{"node": node, "agent": agent})
}
