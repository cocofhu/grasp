package mcp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/mermaidvalidate"
	"github.com/cocofhu/grasp/internal/prompts"
)

// mermaidSyntaxCheck validates a mermaid diagram source. Tests may override.
var mermaidSyntaxCheck = mermaidvalidate.Check

// --- structured plan (set_plan / get_plan / update_plan_status) ------------

// PlanArtifactName is the reserved artifact holding the run's global, two-level
// plan. It is written by set_plan (plan node), read by get_plan, and its item
// statuses are advanced by update_plan_status (implement node).
const PlanArtifactName = "plan.json"

const planNAPlaceholder = "不涉及"

type planSub struct {
	ID     string     `json:"id"`
	Title  string     `json:"title"`
	Detail string     `json:"detail,omitempty"`
	Status planStatus `json:"status"`
}

type planGoal struct {
	ID       string     `json:"id"`
	Title    string     `json:"title"`
	Detail   string     `json:"detail,omitempty"`
	Status   planStatus `json:"status"`
	Subgoals []planSub  `json:"subgoals,omitempty"`
}

// planDiagram is an optional Mermaid (or other) diagram attached to a design section.
// When the object is present, source must be non-empty after trim.
// kind/title/scope support multi-diagram tabs.
type planDiagram struct {
	Kind             string `json:"kind,omitempty"`
	Title            string `json:"title,omitempty"`
	Scope            string `json:"scope,omitempty"`
	Format           string `json:"format,omitempty"`
	Source           string `json:"source"`
	FallbackArtifact string `json:"fallback_artifact,omitempty"`
	Caption          string `json:"caption,omitempty"`
}

type planArchitecture struct {
	Summary  string        `json:"summary"`
	Diagrams []planDiagram `json:"diagrams,omitempty"`
}

type planField struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	PK          *bool  `json:"pk,omitempty"`
	Nullable    *bool  `json:"nullable,omitempty"`
	FK          string `json:"fk,omitempty"`
	Description string `json:"description,omitempty"`
}

type planEntity struct {
	Name          string      `json:"name"`
	Fields        []planField `json:"fields,omitempty"`
	Description   string      `json:"description,omitempty"`
	Relationships []string    `json:"relationships,omitempty"`
}

type planDataDesign struct {
	Summary       string        `json:"summary"`
	Entities      []planEntity  `json:"entities,omitempty"`
	Relationships []string      `json:"relationships,omitempty"`
	Diagrams      []planDiagram `json:"diagrams,omitempty"`
}

type planInterfaceItem struct {
	Name      string        `json:"name"`
	Kind      string        `json:"kind,omitempty"`
	Direction string        `json:"direction,omitempty"`
	Summary   string        `json:"summary,omitempty"`
	Detail    string        `json:"detail,omitempty"`
	Diagrams  []planDiagram `json:"diagrams,omitempty"`
}

type planComponentItem struct {
	Name           string        `json:"name"`
	Responsibility string        `json:"responsibility,omitempty"`
	Dependencies   []string      `json:"dependencies,omitempty"`
	Detail         string        `json:"detail,omitempty"`
	Diagrams       []planDiagram `json:"diagrams,omitempty"`
}

type planInteraction struct {
	Summary  string        `json:"summary"`
	Diagrams []planDiagram `json:"diagrams,omitempty"`
}

type planDoc struct {
	Title        string              `json:"title,omitempty"`
	Architecture *planArchitecture   `json:"architecture,omitempty"`
	DataDesign   *planDataDesign     `json:"data_design,omitempty"`
	Interfaces   []planInterfaceItem `json:"interfaces,omitempty"`
	Components   []planComponentItem `json:"components,omitempty"`
	Interaction  *planInteraction    `json:"interaction,omitempty"`
	TestDesign   string              `json:"test_design,omitempty"`
	Goals        []planGoal          `json:"goals"`
}

func validPlanStatus(s planStatus) bool {
	switch s {
	case planStatusPending, planStatusInProgress, planStatusDone:
		return true
	}
	return false
}

func normPlanStatus(s planStatus) planStatus {
	if validPlanStatus(s) {
		return s
	}
	return planStatusPending
}

func parsePlanDiagram(path string, d *planDiagram) (*planDiagram, error) {
	if d == nil {
		return nil, nil
	}
	src := strings.TrimSpace(d.Source)
	if src == "" {
		return nil, prompts.NewError(prompts.ProductDiagramSourceRequired, prompts.Args{"Path": path})
	}
	format := strings.TrimSpace(d.Format)
	if format == "" {
		format = "mermaid"
	}
	// Mermaid (default) sources must be parseable by the same Mermaid 11.x engine
	// the PlanView frontend uses; non-mermaid formats stay non-empty-only.
	if strings.EqualFold(format, "mermaid") {
		if err := mermaidSyntaxCheck(src); err != nil {
			return nil, prompts.NewError(prompts.ProductDiagramMermaidInvalid, prompts.Args{"Path": path, "Err": err})
		}
	}
	out := &planDiagram{
		Kind:             strings.TrimSpace(d.Kind),
		Title:            strings.TrimSpace(d.Title),
		Scope:            strings.TrimSpace(d.Scope),
		Format:           format,
		Source:           src,
		FallbackArtifact: strings.TrimSpace(d.FallbackArtifact),
		Caption:          strings.TrimSpace(d.Caption),
	}
	return out, nil
}

func defaultDiagramKind(section string) string {
	switch section {
	case string(planDiagramSectionArchitecture):
		return "flowchart"
	case string(planDiagramSectionDataDesign):
		return "er"
	case string(planDiagramSectionInteraction):
		return "sequence"
	default:
		return ""
	}
}

func diagramSourceKey(d planDiagram) string {
	return strings.TrimSpace(d.Source)
}

// parseSectionDiagrams normalizes diagrams[]: validates each entry, infers kind
// from section when empty, and drops duplicate sources.
func parseSectionDiagrams(section string, in []planDiagram) ([]planDiagram, error) {
	var out []planDiagram
	seen := map[string]struct{}{}
	for i, raw := range in {
		d, err := parsePlanDiagram(fmt.Sprintf("%s.diagrams[%d]", section, i), &raw)
		if err != nil {
			return nil, err
		}
		if d == nil {
			continue
		}
		if d.Kind == "" {
			d.Kind = defaultDiagramKind(section)
		}
		key := diagramSourceKey(*d)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, *d)
	}
	return out, nil
}

func isDataDesignSubstantive(summary string) bool {
	s := strings.TrimSpace(summary)
	return s != "" && s != planNAPlaceholder && s != "N/A"
}

func parsePlanFields(entityIdx int, in []planField) ([]planField, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]planField, 0, len(in))
	for fi, f := range in {
		name := strings.TrimSpace(f.Name)
		if name == "" {
			return nil, prompts.NewError(prompts.ProductPlanFieldNameRequired, prompts.Args{"Entity": entityIdx, "Field": fi})
		}
		typ := strings.TrimSpace(f.Type)
		if typ == "" {
			return nil, prompts.NewError(prompts.ProductPlanFieldTypeRequired, prompts.Args{"Entity": entityIdx, "Field": fi})
		}
		out = append(out, planField{
			Name:        name,
			Type:        typ,
			PK:          f.PK,
			Nullable:    f.Nullable,
			FK:          strings.TrimSpace(f.FK),
			Description: strings.TrimSpace(f.Description),
		})
	}
	return out, nil
}

func hasERDiagram(dd *planDataDesign) bool {
	if dd == nil {
		return false
	}
	for _, d := range dd.Diagrams {
		if strings.EqualFold(strings.TrimSpace(d.Kind), "er") && strings.TrimSpace(d.Source) != "" {
			return true
		}
	}
	return false
}

func validateDataDesignHardGate(dd *planDataDesign) error {
	if dd == nil || !isDataDesignSubstantive(dd.Summary) {
		return nil
	}
	if !hasERDiagram(dd) {
		return prompts.NewError(prompts.ProductPlanErRequired, nil)
	}
	if len(dd.Entities) == 0 {
		return prompts.NewError(prompts.ProductPlanEntitiesRequired, nil)
	}
	for i, e := range dd.Entities {
		if len(e.Fields) == 0 {
			return prompts.NewError(prompts.ProductPlanEntityFieldsRequired, prompts.Args{"Index": i})
		}
	}
	return nil
}

func parseArchitecture(in *planArchitecture) (*planArchitecture, error) {
	if in == nil {
		return nil, nil
	}
	summary := strings.TrimSpace(in.Summary)
	diagrams, err := parseSectionDiagrams("architecture", in.Diagrams)
	if err != nil {
		return nil, err
	}
	if summary == "" && len(diagrams) == 0 {
		return nil, nil
	}
	return &planArchitecture{Summary: summary, Diagrams: diagrams}, nil
}

func parseDataDesign(in *planDataDesign) (*planDataDesign, error) {
	if in == nil {
		return nil, nil
	}
	summary := strings.TrimSpace(in.Summary)
	diagrams, err := parseSectionDiagrams("data_design", in.Diagrams)
	if err != nil {
		return nil, err
	}
	var entities []planEntity
	for i, e := range in.Entities {
		name := strings.TrimSpace(e.Name)
		if name == "" {
			return nil, prompts.NewError(prompts.ProductPlanEntityNameRequired, prompts.Args{"Index": i})
		}
		fields, err := parsePlanFields(i, e.Fields)
		if err != nil {
			return nil, err
		}
		ent := planEntity{
			Name:        name,
			Fields:      fields,
			Description: strings.TrimSpace(e.Description),
		}
		for _, r := range e.Relationships {
			if t := strings.TrimSpace(r); t != "" {
				ent.Relationships = append(ent.Relationships, t)
			}
		}
		entities = append(entities, ent)
	}
	var rels []string
	for _, r := range in.Relationships {
		if t := strings.TrimSpace(r); t != "" {
			rels = append(rels, t)
		}
	}
	if summary == "" && len(diagrams) == 0 && len(entities) == 0 && len(rels) == 0 {
		return nil, nil
	}
	out := &planDataDesign{
		Summary:       summary,
		Entities:      entities,
		Relationships: rels,
		Diagrams:      diagrams,
	}
	if err := validateDataDesignHardGate(out); err != nil {
		return nil, err
	}
	return out, nil
}

func parseInterfaces(in []planInterfaceItem) ([]planInterfaceItem, error) {
	if in == nil {
		return nil, nil
	}
	out := make([]planInterfaceItem, 0, len(in))
	for i, item := range in {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			return nil, prompts.NewError(prompts.ProductPlanInterfaceNameRequired, prompts.Args{"Index": i})
		}
		prefix := fmt.Sprintf("interfaces[%d]", i)
		diagrams, err := parseSectionDiagrams(prefix, item.Diagrams)
		if err != nil {
			return nil, err
		}
		out = append(out, planInterfaceItem{
			Name:      name,
			Kind:      strings.TrimSpace(item.Kind),
			Direction: strings.TrimSpace(item.Direction),
			Summary:   strings.TrimSpace(item.Summary),
			Detail:    strings.TrimSpace(item.Detail),
			Diagrams:  diagrams,
		})
	}
	return out, nil
}

func parseComponents(in []planComponentItem) ([]planComponentItem, error) {
	if in == nil {
		return nil, nil
	}
	out := make([]planComponentItem, 0, len(in))
	for i, item := range in {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			return nil, prompts.NewError(prompts.ProductPlanComponentNameRequired, prompts.Args{"Index": i})
		}
		prefix := fmt.Sprintf("components[%d]", i)
		diagrams, err := parseSectionDiagrams(prefix, item.Diagrams)
		if err != nil {
			return nil, err
		}
		c := planComponentItem{
			Name:           name,
			Responsibility: strings.TrimSpace(item.Responsibility),
			Detail:         strings.TrimSpace(item.Detail),
			Diagrams:       diagrams,
		}
		for _, d := range item.Dependencies {
			if t := strings.TrimSpace(d); t != "" {
				c.Dependencies = append(c.Dependencies, t)
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func parseInteraction(in *planInteraction) (*planInteraction, error) {
	if in == nil {
		return nil, nil
	}
	summary := strings.TrimSpace(in.Summary)
	diagrams, err := parseSectionDiagrams("interaction", in.Diagrams)
	if err != nil {
		return nil, err
	}
	if summary == "" && len(diagrams) == 0 {
		return nil, nil
	}
	return &planInteraction{Summary: summary, Diagrams: diagrams}, nil
}

// parsePlan coerces the loosely-typed set_plan arguments into a normalized
// planDoc: it enforces the two-level limit (a subgoal may not carry its own
// subgoals), requires non-empty titles, and assigns stable ids (g1, g1.2) plus
// an initial pending status to every item. Optional SDD design sections are
// validated when present; design keys are optional (goals-only plans are valid).
func parsePlan(args map[string]any) (planDoc, error) {
	raw, _ := json.Marshal(args)
	var in struct {
		Title        string              `json:"title"`
		Architecture *planArchitecture   `json:"architecture"`
		DataDesign   *planDataDesign     `json:"data_design"`
		Interfaces   []planInterfaceItem `json:"interfaces"`
		Components   []planComponentItem `json:"components"`
		Interaction  *planInteraction    `json:"interaction"`
		TestDesign   *string             `json:"test_design"`
		Goals        []struct {
			Title    string `json:"title"`
			Detail   string `json:"detail"`
			Status   string `json:"status"`
			Subgoals []struct {
				Title    string          `json:"title"`
				Detail   string          `json:"detail"`
				Status   string          `json:"status"`
				Subgoals json.RawMessage `json:"subgoals"`
			} `json:"subgoals"`
		} `json:"goals"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return planDoc{}, prompts.NewError(prompts.ProductPlanParse, prompts.Args{"Err": err})
	}
	if len(in.Goals) == 0 {
		return planDoc{}, prompts.NewError(prompts.ProductPlanGoalsRequired, nil)
	}

	arch, err := parseArchitecture(in.Architecture)
	if err != nil {
		return planDoc{}, err
	}
	data, err := parseDataDesign(in.DataDesign)
	if err != nil {
		return planDoc{}, err
	}
	ifaces, err := parseInterfaces(in.Interfaces)
	if err != nil {
		return planDoc{}, err
	}
	comps, err := parseComponents(in.Components)
	if err != nil {
		return planDoc{}, err
	}
	ix, err := parseInteraction(in.Interaction)
	if err != nil {
		return planDoc{}, err
	}
	testDesign := ""
	if in.TestDesign != nil {
		testDesign = strings.TrimSpace(*in.TestDesign)
	}

	doc := planDoc{
		Title:        strings.TrimSpace(in.Title),
		Architecture: arch,
		DataDesign:   data,
		Interfaces:   ifaces,
		Components:   comps,
		Interaction:  ix,
		TestDesign:   testDesign,
	}
	for gi, g := range in.Goals {
		if strings.TrimSpace(g.Title) == "" {
			return planDoc{}, prompts.NewError(prompts.ProductPlanGoalTitleRequired, prompts.Args{"Goal": gi + 1})
		}
		goal := planGoal{ID: fmt.Sprintf("g%d", gi+1), Title: strings.TrimSpace(g.Title),
			Detail: strings.TrimSpace(g.Detail), Status: normPlanStatus(planStatus(g.Status))}
		for si, s := range g.Subgoals {
			if len(s.Subgoals) > 0 {
				return planDoc{}, prompts.NewError(prompts.ProductPlanTooDeep, nil)
			}
			if strings.TrimSpace(s.Title) == "" {
				return planDoc{}, prompts.NewError(prompts.ProductPlanSubgoalTitleRequired, prompts.Args{"Goal": gi + 1, "Subgoal": si + 1})
			}
			goal.Subgoals = append(goal.Subgoals, planSub{ID: fmt.Sprintf("g%d.%d", gi+1, si+1),
				Title: strings.TrimSpace(s.Title), Detail: strings.TrimSpace(s.Detail), Status: normPlanStatus(planStatus(s.Status))})
		}
		doc.Goals = append(doc.Goals, goal)
	}
	return doc, nil
}

// applyPlanStatus sets the status of the item identified by id and reports
// whether an item matched. id may be a leaf (a subgoal, or a big goal with no
// subgoals) or a big goal that has subgoals. For a parent goal:
//   - status "done" cascades to mark all its subgoals done (so the plan-
//     completion contract, which only inspects leaf items, is satisfied);
//   - status "in_progress"/"pending" sets the parent's own displayed status
//     without touching its subgoals (so a just-started goal shows progress and
//     already-done subgoals are never regressed).
//
// Every other parent goal's status is rolled up from its subgoals.
// Design sections are never modified.
func applyPlanStatus(doc *planDoc, id string, status planStatus) bool {
	found := false
	for gi := range doc.Goals {
		g := &doc.Goals[gi]
		if len(g.Subgoals) == 0 {
			if g.ID == id {
				g.Status = status
				found = true
			}
			continue
		}
		parentHit := g.ID == id
		if parentHit && status == planStatusDone {
			for si := range g.Subgoals {
				g.Subgoals[si].Status = planStatusDone
			}
		}
		for si := range g.Subgoals {
			if g.Subgoals[si].ID == id {
				g.Subgoals[si].Status = status
				found = true
			}
		}
		if parentHit && status != planStatusDone {
			// Keep the manually-set parent status; skip the rollup that would
			// otherwise derive it from (unchanged) subgoals.
			g.Status = status
			found = true
			continue
		}
		if parentHit {
			found = true
		}
		g.Status = rollupStatus(g.Subgoals)
	}
	return found
}

// rollupStatus derives a parent goal's status from its subgoals: done when all
// are done, pending when all are pending, otherwise in_progress.
func rollupStatus(subs []planSub) planStatus {
	if len(subs) == 0 {
		return planStatusPending
	}
	allDone, allPending := true, true
	for _, s := range subs {
		if s.Status != planStatusDone {
			allDone = false
		}
		if s.Status != planStatusPending {
			allPending = false
		}
	}
	switch {
	case allDone:
		return planStatusDone
	case allPending:
		return planStatusPending
	default:
		return planStatusInProgress
	}
}

// forEachPlanLeaf visits every leaf item: a goal with no subgoals, or each
// subgoal under a parent. Leaf id rules must stay aligned with ensurePlanComplete
// / planIncomplete and the plan_coverage gate. Design sections are ignored.
func forEachPlanLeaf(doc planDoc, fn func(id, title string, status planStatus)) {
	for _, g := range doc.Goals {
		if len(g.Subgoals) == 0 {
			fn(g.ID, g.Title, g.Status)
			continue
		}
		for _, s := range g.Subgoals {
			fn(s.ID, s.Title, s.Status)
		}
	}
}

// planLeafIDs returns leaf item ids in stable plan order.
func planLeafIDs(doc planDoc) []string {
	var out []string
	forEachPlanLeaf(doc, func(id, _ string, _ planStatus) {
		out = append(out, id)
	})
	return out
}

// PlanLeafIDs returns leaf ids from a plan.json payload. Empty, malformed, or
// leaf-less plans yield nil/empty so callers can fail-open (no coverage required).
func PlanLeafIDs(content string) []string {
	var doc planDoc
	if json.Unmarshal([]byte(content), &doc) != nil || len(doc.Goals) == 0 {
		return nil
	}
	return planLeafIDs(doc)
}

// planIncomplete returns human-readable descriptions of every leaf item not yet
// done (subgoals, plus big goals that have no subgoals). Empty ⇒ plan complete.
func planIncomplete(doc planDoc) []string {
	var out []string
	forEachPlanLeaf(doc, func(id, title string, status planStatus) {
		if status != planStatusDone {
			out = append(out, fmt.Sprintf("%s %s(%s)", id, title, status))
		}
	})
	return out
}

func hasDesignSections(doc planDoc) bool {
	return doc.Architecture != nil ||
		doc.DataDesign != nil ||
		len(doc.Interfaces) > 0 ||
		len(doc.Components) > 0 ||
		doc.Interaction != nil ||
		doc.TestDesign != ""
}

func renderDiagramMarkdown(b *strings.Builder, path string, d *planDiagram) {
	if d == nil {
		return
	}
	meta := d.Format
	if d.Kind != "" {
		meta = d.Kind + "/" + meta
	}
	label := path
	if d.Title != "" {
		label = path + " " + d.Title
	}
	b.WriteString(fmt.Sprintf("- `%s` (%s)", label, meta))
	if d.Scope != "" {
		b.WriteString(" scope=`" + d.Scope + "`")
	}
	b.WriteString("\n")
	src := d.Source
	if len(src) > 120 {
		src = src[:117] + "..."
	}
	b.WriteString("  ```\n  " + strings.ReplaceAll(src, "\n", "\n  ") + "\n  ```\n")
	if d.Caption != "" {
		b.WriteString("  _" + d.Caption + "_\n")
	}
	if d.FallbackArtifact != "" {
		b.WriteString("  fallback: `" + d.FallbackArtifact + "`\n")
	}
}

func renderDiagramsMarkdown(b *strings.Builder, section string, diagrams []planDiagram) {
	for i, d := range diagrams {
		d := d
		renderDiagramMarkdown(b, fmt.Sprintf("%s.diagrams[%d]", section, i), &d)
	}
}

// RenderPlanMarkdown turns a plan.json content string into a human-readable
// GitHub-flavored task list (checkbox per item, with status chips), so the plan
// can be surfaced verbatim in a human_gate body or any markdown consumer. When
// design sections are present they are rendered above the goals tree; goals-only
// plans render just the task list. On any parse error it returns the raw content unchanged.
func RenderPlanMarkdown(l lang.Tag, content string) string {
	var doc planDoc
	if err := json.Unmarshal([]byte(content), &doc); err != nil || len(doc.Goals) == 0 {
		return content
	}
	var b strings.Builder
	if doc.Title != "" {
		b.WriteString("### " + doc.Title + "\n\n")
	}
	if hasDesignSections(doc) {
		b.WriteString(prompts.Text(l, prompts.MarkdownPlanDesign, nil))
		if doc.Architecture != nil {
			sum := doc.Architecture.Summary
			if sum == "" {
				sum = prompts.Text(l, prompts.MarkdownPlanNA, nil)
			}
			b.WriteString("**Architecture** — " + sum + "\n")
			renderDiagramsMarkdown(&b, "architecture", doc.Architecture.Diagrams)
			b.WriteString("\n")
		}
		if doc.DataDesign != nil {
			sum := doc.DataDesign.Summary
			if sum == "" {
				sum = prompts.Text(l, prompts.MarkdownPlanNA, nil)
			}
			b.WriteString("**Data design** — " + sum + "\n")
			for _, e := range doc.DataDesign.Entities {
				b.WriteString("- entity `" + e.Name + "`")
				if e.Description != "" {
					b.WriteString(": " + e.Description)
				}
				b.WriteString("\n")
				for _, f := range e.Fields {
					line := "  - field `" + f.Name + "` " + f.Type
					var tags []string
					if f.PK != nil && *f.PK {
						tags = append(tags, "pk")
					}
					if f.Nullable != nil && *f.Nullable {
						tags = append(tags, "nullable")
					}
					if f.FK != "" {
						tags = append(tags, "fk→"+f.FK)
					}
					if len(tags) > 0 {
						line += " (" + strings.Join(tags, ", ") + ")"
					}
					if f.Description != "" {
						line += " — " + f.Description
					}
					b.WriteString(line + "\n")
				}
				for _, r := range e.Relationships {
					b.WriteString("  - rel: " + r + "\n")
				}
			}
			for _, r := range doc.DataDesign.Relationships {
				b.WriteString("- relationship: " + r + "\n")
			}
			renderDiagramsMarkdown(&b, "data_design", doc.DataDesign.Diagrams)
			b.WriteString("\n")
		}
		if len(doc.Interfaces) > 0 {
			b.WriteString("**Interfaces**\n")
			for i, it := range doc.Interfaces {
				line := "- `" + it.Name + "`"
				if it.Summary != "" {
					line += " — " + it.Summary
				}
				b.WriteString(line + "\n")
				renderDiagramsMarkdown(&b, fmt.Sprintf("interfaces[%d]", i), it.Diagrams)
			}
			b.WriteString("\n")
		}
		if len(doc.Components) > 0 {
			b.WriteString("**Components**\n")
			for i, c := range doc.Components {
				line := "- `" + c.Name + "`"
				if c.Responsibility != "" {
					line += " — " + c.Responsibility
				}
				b.WriteString(line + "\n")
				renderDiagramsMarkdown(&b, fmt.Sprintf("components[%d]", i), c.Diagrams)
			}
			b.WriteString("\n")
		}
		if doc.Interaction != nil {
			sum := doc.Interaction.Summary
			if sum == "" {
				sum = prompts.Text(l, prompts.MarkdownPlanNA, nil)
			}
			b.WriteString("**Interaction** — " + sum + "\n")
			renderDiagramsMarkdown(&b, "interaction", doc.Interaction.Diagrams)
			b.WriteString("\n")
		}
		if doc.TestDesign != "" {
			b.WriteString("**Test design** — " + doc.TestDesign + "\n\n")
		}
		b.WriteString(prompts.Text(l, prompts.MarkdownPlanTasks, nil))
	}
	for _, g := range doc.Goals {
		b.WriteString(planMarkdownLine(l, "", g.ID, g.Title, g.Detail, g.Status))
		for _, s := range g.Subgoals {
			b.WriteString(planMarkdownLine(l, "  ", s.ID, s.Title, s.Detail, s.Status))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func planMarkdownLine(l lang.Tag, indent, id, title, detail string, status planStatus) string {
	box := " "
	if status == planStatusDone {
		box = "x"
	}
	line := fmt.Sprintf("%s- [%s] `%s` %s", indent, box, id, title)
	switch status {
	case planStatusInProgress:
		line += prompts.Text(l, prompts.MarkdownPlanInProgress, nil)
	case planStatusPending:
		line += prompts.Text(l, prompts.MarkdownPlanTodo, nil)
	case planStatusDone:
	}
	if detail != "" {
		line += " — " + detail
	}
	return line + "\n"
}
