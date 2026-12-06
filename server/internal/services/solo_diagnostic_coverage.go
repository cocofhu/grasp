package services

import (
	"slices"
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

type diagnosticProvider struct {
	ID        string    `json:"id"`
	FirstSeen time.Time `json:"firstSeenAt"`
	LastSeen  time.Time `json:"lastSeenAt"`
}

type diagnosticGap struct {
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	Reason string    `json:"reason"`
}

type soloDiagnosticInstance struct {
	models.DiagnosticSandbox
	SessionID string `json:"sessionId"`
}

type diagnosticInstanceCoverage struct {
	soloDiagnosticInstance
	Generation int                  `json:"generation"`
	Providers  []diagnosticProvider `json:"providerInstances,omitempty"`
	Sources    []DiagnosticSource   `json:"sources"`
	Gaps       []diagnosticGap      `json:"runtimeGaps,omitempty"`
}

func (a *diagnosticExport) instanceSource(id uint, source string) *DiagnosticSource {
	if a.instanceLogs[id] == nil {
		a.instanceLogs[id] = make(map[string]*DiagnosticSource)
	}
	if a.instanceLogs[id][source] == nil {
		a.instanceLogs[id][source] = &DiagnosticSource{ID: source, Status: "empty"}
	}
	return a.instanceLogs[id][source]
}

func (s *DiagnosticSource) observe(records, size int, from, to time.Time) {
	if s.Status == "empty" {
		s.Status = "ok"
	}
	if records > 0 {
		switch s.Status {
		case "failed", "timeout", "not_supported", "missing":
			s.Status = "partial"
		}
	}
	s.Records += records
	s.Bytes += size
	if !from.IsZero() && (s.From == nil || from.Before(*s.From)) {
		s.From = &from
	}
	if !to.IsZero() && (s.To == nil || to.After(*s.To)) {
		s.To = &to
	}
}

func (a *diagnosticExport) observeGateway(row models.DiagnosticEvent, size int) {
	a.instanceSource(row.SandboxID, row.Source).observe(1, size, row.At, row.At)
	if row.Instance == "" {
		if row.Status == "running" {
			for _, state := range []*DiagnosticSource{a.instanceSource(row.SandboxID, row.Source), a.sources[row.Source]} {
				if state.Reason == "" {
					state.Status, state.Reason = "partial", "provider_instance_unavailable"
				}
			}
		}
		return
	}
	values := a.providers[row.SandboxID]
	i := slices.IndexFunc(values, func(item diagnosticProvider) bool { return item.ID == row.Instance })
	if i < 0 {
		a.providers[row.SandboxID] = append(values, diagnosticProvider{ID: row.Instance, FirstSeen: row.At, LastSeen: row.At})
	} else {
		values[i].LastSeen = row.At
	}
}

func (a *diagnosticExport) instanceCoverage() []diagnosticInstanceCoverage {
	result := make([]diagnosticInstanceCoverage, 0, len(a.instances))
	for i, instance := range a.instances {
		item := diagnosticInstanceCoverage{soloDiagnosticInstance: soloDiagnosticInstance{instance, instance.OwnerID}, Generation: i, Providers: a.providers[instance.SandboxID]}
		if gap, ok := runtimeDiagnosticGap(instance, a.cutoff); ok {
			item.Gaps = append(item.Gaps, gap)
		}
		for _, sourceID := range []string{"gateway.events", "sandbox.runtime_log", "sandbox.container_log"} {
			source := *a.instanceSource(instance.SandboxID, sourceID)
			initial := diagnosticCoverage([]models.DiagnosticSandbox{instance}, sourceID)
			if source.Status == "empty" || initial.Status == "expired" {
				if initial.Status != "empty" {
					source.Status, source.Reason = initial.Status, initial.Reason
				}
			}
			if source.Status == "empty" && sourceID != "gateway.events" {
				source.Status, source.Reason = "missing", "no_archive"
			}
			if sourceID == "sandbox.runtime_log" && len(item.Gaps) > 0 && source.Status == "ok" {
				source.Status, source.Reason = "partial", item.Gaps[0].Reason
				if combined := a.sources[sourceID]; combined.Status == "ok" {
					combined.Status, combined.Reason = source.Status, source.Reason
				}
			}
			item.Sources = append(item.Sources, source)
		}
		result = append(result, item)
	}
	return result
}

func runtimeDiagnosticGap(instance models.DiagnosticSandbox, cutoff time.Time) (diagnosticGap, bool) {
	end, reason := cutoff, "awaiting_periodic_collection"
	if instance.UnavailableAt != nil && instance.UnavailableAt.Before(cutoff) {
		end, reason = *instance.UnavailableAt, "unavailable_before_archive"
	} else if instance.EndedAt != nil && instance.EndedAt.Before(cutoff) {
		end, reason = *instance.EndedAt, "ended_before_archive"
	}
	start := instance.OpenedAt
	if instance.LastRuntimeAt != nil && instance.LastRuntimeAt.After(start) {
		start = *instance.LastRuntimeAt
	}
	return diagnosticGap{From: start, To: end, Reason: reason}, !start.IsZero() && start.Before(end)
}
