package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	gatenode "github.com/cocofhu/grasp/internal/models/nodereg"
	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/prompts"

	"github.com/rs/zerolog/log"
)

// GateArtifactSaveResult is returned after a successful human primary-artifact save.
type GateArtifactSaveResult struct {
	ID        string              `json:"id"`
	Name      string              `json:"name"`
	Kind      models.ArtifactKind `json:"kind"`
	SizeBytes int                 `json:"sizeBytes"`
	UpdatedAt time.Time           `json:"updatedAt"`
	ETag      string              `json:"etag"`
	NodeID    string              `json:"nodeId"`
	// Content is the normalized payload actually stored (Parse*/indent may differ from the request).
	Content string `json:"content"`
}

// ListGatePrimaryProducts returns the primary artifacts for a pending gate,
// with kind/readonly enriched from the artifact store when present.
func (e *Engine) ListGatePrimaryProducts(runID, gateNodeID string) ([]gatenode.GatePrimaryProduct, error) {
	c, gate, node, err := e.loadPendingGate(runID, gateNodeID)
	if err != nil {
		return nil, err
	}
	_ = gate
	produces := collectUpstreamProduces(c, node)
	items := gatenode.GatePrimaryProducts(node, produces)
	for i := range items {
		if a, ok := e.artifactMeta(runID, items[i].Name); ok && strings.TrimSpace(a.Kind) != "" {
			items[i].Kind = models.ArtifactKind(a.Kind)
		}
		items[i].Readonly = gatenode.IsReadonlyArtifactKind(items[i].Kind)
	}
	return items, nil
}

// SaveGateArtifact saves a primary artifact while a gate is pending
// (waiting_human, unresolved). It validates via Parse*/basics, upserts the
// artifact store, syncs the bound upstream iteration's nodeExecutions outputs,
// refreshes gate BodyMd, and appends a human-edit trace event.
//
// ifMatch, when non-empty, must equal the current ETag or the save is rejected
// with a conflict error (last-write-wins still applies when ifMatch is omitted).
func (e *Engine) SaveGateArtifact(runID, gateNodeID, name, content, ifMatch string) (*GateArtifactSaveResult, error) {
	if e.IsHalted() {
		return nil, errServerHalting
	}
	unlock := e.lockResume(runID + ":" + gateNodeID + ":artifact")
	defer unlock()

	c, gate, node, err := e.loadPendingGate(runID, gateNodeID)
	if err != nil {
		return nil, err
	}

	produces := collectUpstreamProduces(c, node)
	if !gatenode.GateAllowsArtifact(node, name, produces) {
		return nil, apperr.New(http.StatusBadRequest, apperr.GateArtifactNotPrimary, fmt.Sprintf("artifact %q is not this gate's primary artifact", name), map[string]any{"name": name})
	}

	storeKind := models.ArtifactKindUnset
	if a, ok := e.artifactMeta(runID, name); ok {
		storeKind = models.ArtifactKind(a.Kind)
	}
	if gatenode.IsNonTextPrimary(name, storeKind) {
		return nil, errArtifactReadonly(name)
	}

	norm, err := mcp.ValidateHumanArtifactContent(name, content)
	if err != nil {
		return nil, err
	}

	// Optional optimistic concurrency: compare against current store content.
	if ifMatch != "" {
		if cur, ok := e.store.Get(runID, name); ok {
			curETag := artifactETag(cur, 0)
			// Prefer DB metadata when available.
			if a, aok := e.artifactMeta(runID, name); aok {
				curETag = artifactETag(a.Content, a.SizeBytes)
				if !a.UpdatedAt.IsZero() {
					curETag = artifactETagWithTime(a.Content, a.UpdatedAt)
				}
			}
			if ifMatch != curETag {
				return nil, errArtifactConflict
			}
		}
	}

	id, err := e.store.Save(runID, node.ID, norm.Name, string(norm.Kind), norm.Content)
	if err != nil {
		return nil, err
	}

	// Sync upstream iteration snapshot so preview + {{nodes.*.outputs.*}} see the edit.
	e.syncUpstreamOutputs(c, &gate, node, norm)

	// Refresh BodyMd from template so fallback markdown preview stays current.
	if bt, _ := node.Config["body_template"].(string); strings.TrimSpace(bt) != "" {
		// Reload outputs into ctx after sync (loadCtx picks latest per node).
		if c2, err2 := e.loadCtx(runID); err2 == nil {
			gate.BodyMd = e.interpolate(c2, bt)
			logDB(e.db.Save(&gate), runID, "refresh gate body after human artifact edit")
		}
	}

	detail := c.runText(prompts.TraceGateArtifactEdit, prompts.Args{"Name": norm.Name, "Kind": norm.Kind, "Size": len(norm.Content)})
	e.appendTrace(c, models.TraceEntry{NodeID: gateNodeID, Event: models.TraceEventArtifactEdit, Detail: detail})

	// Notify UI subscribers (run detail / inbox) to refresh.
	msg, _ := json.Marshal(map[string]any{
		"type": "artifact_edit", "runId": runID, "nodeId": gateNodeID, "name": norm.Name,
	})
	e.broker.Publish(runID, msg)

	a, ok := e.artifactMeta(runID, name)
	updatedAt := time.Now()
	size := len(norm.Content)
	if ok {
		if !a.UpdatedAt.IsZero() {
			updatedAt = a.UpdatedAt
		} else if !a.CreatedAt.IsZero() {
			updatedAt = a.CreatedAt
		}
		size = a.SizeBytes
		id = a.ID
	}
	etag := artifactETagWithTime(norm.Content, updatedAt)
	log.Info().Str("run_id", runID).Str("gate", gateNodeID).Str("artifact", name).Int("size", size).
		Msg("human gate artifact saved")

	return &GateArtifactSaveResult{
		ID: id, Name: norm.Name, Kind: norm.Kind, SizeBytes: size,
		UpdatedAt: updatedAt, ETag: etag, NodeID: node.ID, Content: norm.Content,
	}, nil
}

// errArtifactConflict is returned when If-Match does not match current ETag.
var errArtifactConflict = apperr.New(http.StatusConflict, apperr.ArtifactConflict, "artifact was updated externally; refresh and retry", nil)

func (e *Engine) loadPendingGate(runID, gateNodeID string) (*execCtx, models.Gate, *models.Node, error) {
	c, err := e.loadCtx(runID)
	if err != nil {
		return nil, models.Gate{}, nil, err
	}
	switch c.run.Status {
	case models.RunStatusCancelled, models.RunStatusFailed, models.RunStatusCompleted:
		return nil, models.Gate{}, nil, errRunAlreadyEnded
	case models.RunStatusWaitingHuman:
		// ok
	default:
		return nil, models.Gate{}, nil, apperr.New(http.StatusConflict, apperr.GateRunNotWaiting, "artifacts cannot be edited while the run is "+string(c.run.Status), map[string]any{"status": string(c.run.Status)})
	}
	node := c.graph.FindNode(gateNodeID)
	if node == nil || node.Type != models.NodeTypeHumanGate {
		return nil, models.Gate{}, nil, errGateNodeNotFound
	}
	gate, err := e.latestPendingGate(runID, gateNodeID)
	if err != nil {
		return nil, models.Gate{}, nil, err
	}
	return c, gate, node, nil
}

func collectUpstreamProduces(c *execCtx, gateNode *models.Node) []string {
	var names []string
	seen := map[string]bool{}
	for _, p := range gatenode.GatePrimaryProducts(gateNode, nil) {
		if p.NodeID == "" {
			continue
		}
		up := c.graph.FindNode(p.NodeID)
		if up == nil {
			continue
		}
		for _, s := range nodereg.DeclaredSchemas(up.Caps) {
			if n := s.ArtifactName; n != "" && !seen[n] {
				seen[n] = true
				names = append(names, n)
			}
		}
	}
	return names
}

func (e *Engine) syncUpstreamOutputs(c *execCtx, gate *models.Gate, gateNode *models.Node, norm mcp.HumanArtifactNormalized) {
	// Resolve which upstream node+iteration owns this product.
	upNodeID := gate.UpstreamNodeID
	upIter := gate.UpstreamIteration
	products := gatenode.GatePrimaryProducts(gateNode, nil)
	for _, p := range products {
		if p.Name != norm.Name {
			continue
		}
		if p.NodeID != "" {
			upNodeID = p.NodeID
		}
		break
	}
	if upNodeID == "" {
		// artifact()-only refs: store is enough (interpolate reads Artifact()).
		return
	}
	if upIter <= 0 {
		upIter = c.iter[upNodeID]
	}
	if upIter <= 0 {
		return
	}

	var sr models.StateRun
	if err := e.db.Where("run_id = ? AND node_id = ? AND iteration = ?", c.run.ID, upNodeID, upIter).First(&sr).Error; err != nil {
		log.Warn().Str("run_id", c.run.ID).Str("node_id", upNodeID).Int("iter", upIter).
			Err(err).Msg("sync upstream outputs: state_run not found")
		return
	}
	outs := sr.Outputs
	if outs == nil {
		outs = map[string]any{}
	}
	applyHumanArtifactOutputs(c.nodeLanguage(upNodeID), outs, norm)
	sr.Outputs = outs
	logDB(e.db.Omit(stateRunTakeoverCols...).Save(&sr), c.run.ID, "sync upstream outputs after human artifact edit")
	c.nodeOutputs[upNodeID] = outs
}

func (e *Engine) artifactMeta(runID, name string) (api.Artifact, bool) {
	return artifact.RunReads(e.db).RunRecord(e.db.Statement.Context, runID, name)
}

func artifactETag(content string, size int) string {
	sum := sha256.Sum256([]byte(content))
	if size <= 0 {
		size = len(content)
	}
	return fmt.Sprintf("W/\"%d-%s\"", size, hex.EncodeToString(sum[:8]))
}

func artifactETagWithTime(content string, t time.Time) string {
	sum := sha256.Sum256([]byte(content))
	return fmt.Sprintf("W/\"%d-%s\"", t.UnixNano(), hex.EncodeToString(sum[:8]))
}

// ArtifactETag returns the concurrency token for an artifact payload.
// Prefer UpdatedAt when present so it matches SaveGateArtifact / If-Match.
func ArtifactETag(content string, sizeBytes int, updatedAt time.Time) string {
	if !updatedAt.IsZero() {
		return artifactETagWithTime(content, updatedAt)
	}
	return artifactETag(content, sizeBytes)
}

// IsArtifactConflict reports whether err is an external-update conflict.
func IsArtifactConflict(err error) bool {
	return errors.Is(err, errArtifactConflict)
}

// syncAfterPrimaryArtifactWrite is the MCP WriteArtifact post-Save hook.
// Every successful write publishes artifact_edit (name included) so the ReAct
// preview tab can hot-reload. Mapped primary products (page.html, research.json, …)
// during review or waiting_human additionally sync StateRun.outputs and refresh
// pending gate BodyMd — symmetric with SaveGateArtifact. Non-primary names and
// in-flight first runs skip that output sync. Save failures never reach this hook.
// The opening Publish is the only artifact_edit for this write (do not emit a
// second nameless frame — busy UIs would refetch the artifact list twice).
func (e *Engine) syncAfterPrimaryArtifactWrite(runID, nodeID, name, content, kind string) {
	// Record every WriteArtifact, including in-flight runs that skip the
	// output sync below. An identical body does not bump revision, so the
	// name has to live on the execution row to survive a process restart.
	e.noteArtifactVisitWrite(runID, nodeID, name)
	if nodeID != "" {
		e.broker.Publish(runID, artifactEditMsg(runID, nodeID, name, ""))
	}
	outKey, mapped := gatenode.ArtifactToOutputKey[name]
	if !mapped || nodeID == "" {
		return
	}
	// Scope: review phase or run already waiting on human. Skip ordinary
	// first-pass agent writes so we do not race finalize*/saveState.
	if !e.host.InReviewPhase(runID) {
		var run models.Run
		if err := e.db.Select("status").Where("id = ?", runID).First(&run).Error; err != nil || run.Status != models.RunStatusWaitingHuman {
			return
		}
	}

	var sr models.StateRun
	// Prefer the active node's current iteration row; fall back to latest.
	err := e.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&sr).Error
	if err != nil {
		return
	}
	if sr.Status == models.NodeRunStatusFailed || sr.Status == models.NodeRunStatusCancelled {
		return
	}

	outs := sr.Outputs
	if outs == nil {
		outs = map[string]any{}
	}
	if outKey == string(models.WorkflowOutputKeyPage) || name == "page.html" {
		outs["page"] = content
	} else {
		// Structured products: keep raw JSON + rendered markdown when possible.
		outs[outKey+"_json"] = content
		if render := structuredRenderForArtifact(name); render != nil {
			outs[outKey] = render(e.host.ActiveLanguage(runID), content)
		}
	}
	sr.Outputs = outs
	logDB(e.db.Omit(stateRunTakeoverCols...).Save(&sr), runID, "sync outputs after WriteArtifact")

	c, err := e.loadCtx(runID)
	if err != nil {
		return
	}
	c.nodeOutputs[nodeID] = outs
	e.refreshPendingGatesForProducer(c, nodeID)
	_ = kind // kind reserved for future etag/content-type signals
}

// noteArtifactVisitWrite appends name onto the latest execution of nodeID.
// The column is written as JSON text so a later read through the serializer
// restores the list without a full-row Save racing other execution fields.
func (e *Engine) noteArtifactVisitWrite(runID, nodeID, name string) {
	name = strings.TrimSpace(name)
	if e == nil || e.db == nil || runID == "" || nodeID == "" || name == "" {
		return
	}
	var sr models.StateRun
	if err := e.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&sr).Error; err != nil {
		return
	}
	for _, w := range sr.ArtifactVisitWrites {
		if w == name {
			return
		}
	}
	writes := append(append([]string{}, sr.ArtifactVisitWrites...), name)
	raw, err := json.Marshal(writes)
	if err != nil {
		return
	}
	logDB(e.db.Model(&models.StateRun{}).Where("id = ?", sr.ID).Update("artifact_visit_writes", string(raw)), runID, "note artifact visit write")
}

// structuredRenderForArtifact returns a markdown renderer for known structured
// artifact names, or nil when the artifact has no companion markdown output.
func structuredRenderForArtifact(name string) func(lang.Tag, string) string {
	switch name {
	case mcp.ResearchArtifactName:
		return mcp.RenderResearchMarkdown
	case mcp.PlanArtifactName:
		return mcp.RenderPlanMarkdown
	case mcp.ReviewArtifactName:
		return mcp.RenderReviewMarkdown
	case mcp.TestResultArtifactName:
		return mcp.RenderTestResultMarkdown
	case mcp.ClarifiedRequirementArtifactName:
		return mcp.RenderClarifiedRequirementMarkdown
	case mcp.ImplementationResultArtifactName:
		return mcp.RenderImplementationResultMarkdown
	case mcp.MergeRequestArtifactName:
		return mcp.RenderMergeRequestMarkdown
	default:
		return nil
	}
}
