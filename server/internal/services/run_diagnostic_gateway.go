package services

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cocofhu/grasp/internal/sandbox"
)

func (a *runDiagnosticExport) collectRunGateway(ctx context.Context, mgr *sandbox.Manager) error {
	work, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	remaining := 50
	for _, i := range a.instances {
		state := a.instanceSource(i.SandboxID, "gateway.events")
		if i.EndedAt != nil && i.EndedAt.Before(a.cutoff.Add(-14*24*time.Hour)) {
			state.Status, state.Reason = "expired", "gateway_retention_14d"
			continue
		}
		if err := a.readRunJournal(work, mgr, &remaining, i.GatewayID, i.SandboxID, fmt.Sprintf("sandbox/%d/gateway-events.jsonl", i.SandboxID), state); err != nil {
			return err
		}
	}
	for j := range a.legacy {
		item := &a.legacy[j]
		if err := a.readRunJournal(work, mgr, &remaining, item.gatewayName, 0, fmt.Sprintf("sandbox/archive-%d/gateway-events.jsonl", item.ArchiveID), &item.Gateway); err != nil {
			return err
		}
	}
	return nil
}
func (a *runDiagnosticExport) readRunJournal(work context.Context, mgr *sandbox.Manager, remaining *int, gatewayID string, id uint, path string, state *DiagnosticSource) error {

	if gatewayID == "" {
		state.Status, state.Reason = "missing", "no_gateway_binding"
		return nil
	}
	var buf runDiagnosticRows
	var cursor uint64
	for pageIndex := 0; ; pageIndex++ {
		if work.Err() != nil {
			state.Status, state.Reason = "timeout", "gateway_deadline"
			break
		}
		if pageIndex == 5 || *remaining == 0 {
			state.Status, state.Reason = "truncated", "page_limit"
			break
		}
		*remaining--
		page, err := mgr.DiagnosticEvents(work, gatewayID, cursor)
		if err != nil {
			state.Status, state.Reason = "failed", "gateway_read"
			if errors.Is(err, sandbox.ErrDiagnosticEventsUnsupported) {
				state.Status, state.Reason = "not_supported", "journal_unavailable"
			}
			if work.Err() != nil {
				state.Status, state.Reason = "timeout", "gateway_deadline"
			}
			break
		}
		if page.PrunedThrough > 0 {
			state.Status, state.Reason = "expired", "gateway_retention_14d"
		}
		for _, e := range page.Events {
			if e.ID <= cursor || e.At.IsZero() || e.At.After(a.cutoff) {
				continue
			}
			line := diagnosticLine{At: e.At.UTC(), TimeKind: "source", Seq: e.ID, Source: "gateway.events", Kind: a.scope.ID(e.Kind),
				SandboxID: id, RequestID: a.scope.ID(e.RequestID), Instance: a.scope.ID(e.Instance), Status: a.scope.ID(e.To), Previous: a.scope.ID(e.From)}
			if !a.appendRow(&buf, line, nil) {
				state.Status, state.Reason = "truncated", "source_limit"
				break
			}
		}
		if state.Status == "truncated" || !page.HasMore {
			break
		}
		if page.Next <= cursor {
			state.Status, state.Reason = "partial", "gateway_cursor"
			break
		}
		cursor = page.Next
	}
	if buf.count > 0 {
		if state.Status != "empty" {
			state.Status = "partial"
		}
		files := a.files
		if err := a.add(path, "gateway.events", buf.Bytes(), buf.count, buf.from, buf.to); err != nil {
			return err
		}
		if a.files > files {
			state.Observe(buf.count, buf.Len(), buf.from, buf.to)
		} else {
			state.Status, state.Reason = "truncated", "zip_limit"
		}
	} else if state.Status == "empty" {
		state.Status, state.Reason = "missing", "no_events_at_cutoff"
	}
	return nil
}

func (a *runDiagnosticExport) finishRun() error {
	instances := make([]map[string]any, 0, len(a.instances))
	for _, i := range a.instances {
		item := map[string]any{"sandboxId": i.SandboxID, "initialNodeId": a.scope.ID(i.NodeID), "initialIteration": i.Iteration, "openedAt": i.OpenedAt}
		ended := i.EndedAt != nil && !i.EndedAt.After(a.cutoff)
		if ended {
			item["endedAt"] = i.EndedAt
		}
		var sources []DiagnosticSource
		for _, name := range []string{"gateway.events", "sandbox.runtime_log", "sandbox.container_log"} {
			src := a.instanceSource(i.SandboxID, name)
			if src.Status == "empty" {
				src.Status, src.Reason = "missing", "no_archive"
				if name == "sandbox.runtime_log" {
					switch {
					case i.RuntimeState == "failed" || i.RuntimeState == "timeout" || i.RuntimeState == "not_supported":
						src.Status, src.Reason = i.RuntimeState, "archive_capture"
					case i.LastRuntimeAt != nil && !i.LastRuntimeAt.After(a.cutoff):
						src.Status, src.Reason = "empty", "empty_capture"
					case ended:
						src.Reason = "destroyed_without_archive"
					default:
						src.Reason = "awaiting_archive"
					}
				}
			}
			if name == "sandbox.runtime_log" && i.RuntimePruned > 0 || name == "sandbox.container_log" && i.ContainerPruned > 0 {
				src.Status, src.Reason = "partial", "retention"
			}
			if src.Reason != "" {
				total := a.sources[name]
				if total.Reason == "" {
					total.Status, total.Reason = src.Status, src.Reason
					if total.Records > 0 {
						total.Status = "partial"
					}
				}
			}
			sources = append(sources, *src)
		}
		item["sources"] = sources
		instances = append(instances, item)
	}
	if len(a.instances) == 0 && len(a.legacy) == 0 {
		a.sources["gateway.events"].Status, a.sources["gateway.events"].Reason = "missing", "no_recorded_binding"
	}
	if len(a.instances) == 0 || len(a.legacy) > 0 {
		state := a.sources["sandbox.runtime_log"]
		if state.Reason == "" {
			state.Status, state.Reason = "missing", "no_recorded_binding"
			if state.Records > 0 {
				state.Status = "partial"
			}
		}
	}
	for _, item := range a.legacy {
		if g := a.sources["gateway.events"]; g.Reason == "" && item.Gateway.Reason != "" {
			g.Status, g.Reason = item.Gateway.Status, item.Gateway.Reason
			if g.Records > 0 {
				g.Status = "partial"
			}
		}
	}
	if a.include && !a.scope.Verified {
		for _, name := range []string{"agent.acp", "mcp.activity", "run.trace"} {
			if s := a.sources[name]; s.Records > 0 && s.Reason == "" {
				s.Status, s.Reason = "partial", "unverified_content"
			}
		}
	}
	if err := a.writeTimeline(); err != nil {
		return err
	}
	var summary bytes.Buffer
	fmt.Fprintf(&summary, "Run %s (%s)\nCutoff %s\nNode visits %d\n", a.owner.id, a.status, a.cutoff.Format(time.RFC3339Nano), a.visits)
	a.complete = true
	for _, s := range a.sourceList() {
		fmt.Fprintf(&summary, "%s  %s  %d  %s\n", s.ID, s.Status, s.Records, s.Reason)
		if s.Reason != "" {
			a.complete = false
		}
	}
	if err := a.zip.Add(a.prefix+"summary.txt", summary.Bytes(), 1<<20); err != nil {
		return err
	}
	return a.finishManifest(map[string]any{"runId": a.owner.id, "status": a.status, "instances": instances, "legacyInstances": a.legacy, "nodeVisits": a.visits, "contentVerified": a.scope.Verified})
}
