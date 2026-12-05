package services

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type legacyDiagnosticInstance struct {
	RunID       string `json:"runId"`
	Attribution string `json:"attribution"`
}

// Only the exact historical format emitted by OpenSoloSandbox can prove an
// old run's ownership after its live Sandbox row was removed.
func (a *diagnosticExport) discoverLegacyRuns(tx *gorm.DB) error {
	id, err := uuid.Parse(a.session.ID)
	if err != nil || id.String() != a.session.ID {
		return nil
	}
	prefix := models.SoloArtifactRunPrefix + sanitizeID(a.session.ID) + "-"
	var discoveryErr error
	for _, query := range []*gorm.DB{
		tx.Model(&models.SandboxLog{}).Where("updated_at <= ?", a.cutoff),
		tx.Model(&models.AuditEvent{}).Where("action = ? AND occurred_at <= ?", models.AuditActionMCPCall, a.cutoff),
	} {
		var values []string
		err := readDiagnosticPart(query, func(part *gorm.DB) error {
			return part.Where("run_id LIKE ?", prefix+"%").Distinct("run_id").Order("run_id").Limit(1000).Pluck("run_id", &values).Error
		})
		if err != nil {
			discoveryErr = errors.Join(discoveryErr, err)
			continue
		}
		for _, run := range values {
			short, match := strings.CutPrefix(run, prefix)
			if !match || len(short) != 8 || short != strings.ToLower(short) {
				continue
			}
			if _, err := hex.DecodeString(short); err != nil {
				continue
			}
			if !slices.Contains(a.legacyRunIDs, run) {
				a.legacyRunIDs = append(a.legacyRunIDs, run)
			}
		}
	}
	return discoveryErr
}

func (a *diagnosticExport) collectLegacyDiagnostics(tx *gorm.DB) error {
	runs := slices.Clone(a.legacyRunIDs)
	for _, instance := range a.instances {
		if instance.RunID == "" {
			continue
		}
		if state := a.instanceSource(instance.SandboxID, "sandbox.container_log"); state.Records > 0 {
			runs = slices.DeleteFunc(runs, func(run string) bool { return run == instance.RunID })
		} else if !slices.Contains(runs, instance.RunID) {
			runs = append(runs, instance.RunID)
		}
	}
	if len(runs) == 0 {
		return nil
	}
	const source = "sandbox.container_log"
	query := tx.Where("run_id IN ?", runs).Select("id", "run_id", "content", "updated_at")
	return pageDiagnosticRows(query, "updated_at", a.cutoff, 8,
		func(row models.SandboxLog) (time.Time, any) { return row.UpdatedAt, row.ID },
		func(row models.SandboxLog) error {
			// The old archive predates capture-time binding data. Its only
			// exportable part is the same typed projection as the default ZIP.
			record := models.SoloDiagnosticLog{At: row.UpdatedAt, Source: source, Data: []byte(row.Content), Restricted: true}
			for _, instance := range a.instances {
				if instance.RunID == row.RunID {
					record.SandboxID = instance.SandboxID
					break
				}
			}
			data, count, from, to := a.projectDiagnosticLog(record)
			if count == 0 {
				return nil
			}
			state := a.sources[source]
			if a.include && state.Reason == "" {
				state.Status, state.Reason = "partial", "unverified_historical_content"
			}
			return a.add(fmt.Sprintf("sandbox/legacy/%s/container-%d.jsonl", row.RunID, row.ID), source, data, count, from, to)
		})
}

func (a *diagnosticExport) legacyInstances() []legacyDiagnosticInstance {
	var out []legacyDiagnosticInstance
	for _, run := range a.legacyRunIDs {
		if !slices.ContainsFunc(a.instances, func(instance models.SoloDiagnosticSandbox) bool { return instance.RunID == run }) {
			out = append(out, legacyDiagnosticInstance{RunID: run, Attribution: "inferred_prefix"})
		}
	}
	return out
}
