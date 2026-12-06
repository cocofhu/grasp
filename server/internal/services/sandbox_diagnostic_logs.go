package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox"
	"github.com/cocofhu/grasp/internal/solodiag"
	"github.com/cocofhu/grasp/internal/textutil"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func saveDiagnosticBlock(tx *gorm.DB, instance models.SoloDiagnosticSandbox, block sandbox.RuntimeDiagnosticBlock, cursors map[string]int64, mask solodiag.Redactor, known bool, at time.Time) error {
	if len(block.Stream) > 64 || solodiag.ID(block.Stream) == "" ||
		block.From < 0 || block.To <= block.From || len(block.Content) > 1<<20 {
		return nil
	}
	var stream models.SoloDiagnosticStream
	err := tx.Take(&stream, "sandbox_id = ? AND stream = ?", instance.SandboxID, block.Stream).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if stream.Offset != cursors[block.Stream] || block.From < stream.Offset {
		return nil // another collector advanced this stream
	}
	var content bytes.Buffer
	capped := false
	for _, line := range bytes.Split([]byte(block.Content), []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		var clean json.RawMessage
		if known {
			clean = mask.JSON(line)
		} else {
			// A restarted Server may have missed a credential rotation. The
			// runtime's finite fields remain useful without publishing its text.
			var row struct {
				At      time.Time `json:"ts"`
				Level   string    `json:"level"`
				Event   string    `json:"event,omitempty"`
				SID     string    `json:"sid,omitempty"`
				OID     string    `json:"oid,omitempty"`
				Dropped int64     `json:"dropped,omitempty"`
			}
			if json.Unmarshal(line, &row) == nil {
				row.Level, row.Event = solodiag.ID(row.Level), solodiag.ID(row.Event)
				row.SID, row.OID = solodiag.ID(row.SID), solodiag.ID(row.OID)
				clean, _ = json.Marshal(row)
			}
		}
		if len(clean) == 0 || content.Len()+len(clean)+1 > 1<<20 {
			capped = true
			continue
		}
		content.Write(clean)
		content.WriteByte('\n')
	}
	capture := models.SoloDiagnosticLog{
		SandboxID: instance.SandboxID, SessionID: instance.SessionID, Source: "sandbox.runtime_log", At: at, Stream: block.Stream,
		FromOffset: block.From, ToOffset: block.To, Gap: block.Gap, Truncated: capped, Restricted: !known, Data: content.Bytes(),
	}
	if err := tx.Create(&capture).Error; err != nil {
		return err
	}
	stream = models.SoloDiagnosticStream{SandboxID: instance.SandboxID, Stream: block.Stream, Offset: block.To}
	if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&stream).Error; err != nil {
		return err
	}
	cursors[block.Stream] = block.To
	return pruneDiagnosticLogs(tx, instance.SandboxID, capture.Source, diagnosticRuntimeSize, 256, "runtime_pruned")
}

func (s *SandboxService) saveDiagnosticContainer(ctx context.Context, row *models.Sandbox, text string, truncated bool) {
	if row.Purpose != SandboxPurposeSolo || row.ThreadID == "" {
		return
	}
	mask, known := s.diagnosticRedactor(row.ID)
	// An older or reattached workload can have used a retired credential
	// whose value is no longer available here. Keep the existing log viewer
	// independent and withhold that unverified text from diagnostic ZIPs.
	if !known {
		s.recordDiagnostic(ctx, models.SoloDiagnosticEvent{
			SessionID: row.ThreadID, SandboxID: row.ID, Kind: "sandbox.container_content_unverified",
		})
		return
	}
	clean := mask.Text(text)
	if len(clean) > diagnosticContainerSize {
		clean = textutil.TruncateTailBytes(clean, diagnosticContainerSize, "…(truncated)…\n")
		truncated = true
	}
	capture := models.SoloDiagnosticLog{
		SandboxID: row.ID, SessionID: row.ThreadID, Source: "sandbox.container_log", At: time.Now().UTC(),
		Truncated: truncated, Data: []byte(clean),
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockDiagnosticOwner(tx, row.ThreadID); err != nil {
			return err
		}
		var previous models.SoloDiagnosticLog
		err := tx.Select("data").Where("sandbox_id = ? AND source = ?", row.ID, capture.Source).Order("id DESC").Take(&previous).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		capture.Data = containerLogDelta(previous.Data, capture.Data)
		if len(capture.Data) == 0 {
			return nil
		}
		if err := tx.Create(&capture).Error; err != nil {
			return err
		}
		return pruneDiagnosticLogs(tx, row.ID, capture.Source, 6*diagnosticContainerSize, 6, "container_pruned")
	})
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		log.Warn().Msg("write Solo container diagnostics failed")
	}
}

// The last timestamped row identifies the overlap between two container log
// tails, even when the older rows have rotated out. Keep unstructured lines
// when an overlap cannot be established.
func containerLogDelta(previous, current []byte) []byte {
	last := bytes.TrimRight(previous, "\r\n")
	last = last[bytes.LastIndexByte(last, '\n')+1:]
	var row struct {
		At time.Time `json:"ts"`
	}
	if len(last) == 0 || json.Unmarshal(last, &row) != nil || row.At.IsZero() {
		return current
	}
	for rest := current; len(rest) > 0; {
		line, next, _ := bytes.Cut(rest, []byte{'\n'})
		if bytes.Equal(bytes.TrimSuffix(line, []byte{'\r'}), last) {
			return next
		}
		rest = next
	}
	return current
}

func pruneDiagnosticLogs(tx *gorm.DB, id uint, source string, maxBytes, keep int, counter string) error {
	var rows []struct {
		ID   uint64
		Size int
	}
	if err := tx.Model(&models.SoloDiagnosticLog{}).Select("id, length(data) AS size").
		Where("sandbox_id = ? AND source = ?", id, source).Order("id DESC").Scan(&rows).Error; err != nil {
		return err
	}
	var removed []uint64
	total, expired := 0, 0
	for i, row := range rows {
		total += row.Size
		if total > maxBytes || i >= keep {
			removed = append(removed, row.ID)
			expired += row.Size
		}
	}
	if len(removed) == 0 {
		return nil
	}
	if err := tx.Delete(&models.SoloDiagnosticLog{}, "id IN ?", removed).Error; err != nil {
		return err
	}
	return tx.Model(&models.SoloDiagnosticSandbox{}).Where("sandbox_id = ?", id).
		UpdateColumn(counter, gorm.Expr(counter+" + ?", expired)).Error
}

func deleteSoloDiagnostics(tx *gorm.DB, id string) error {
	if err := lockDiagnosticOwner(tx, id); err != nil {
		return err
	}
	instances := tx.Model(&models.SoloDiagnosticSandbox{}).Select("sandbox_id").Where("session_id = ?", id)
	if err := tx.Delete(&models.SoloDiagnosticStream{}, "sandbox_id IN (?)", instances).Error; err != nil {
		return err
	}
	for _, table := range []any{&models.SoloDiagnosticEventRetention{}, &models.SoloDiagnosticEvent{}, &models.SoloDiagnosticLog{}, &models.SoloDiagnosticSandbox{}} {
		if err := tx.Delete(table, "session_id = ?", id).Error; err != nil {
			return err
		}
	}
	return nil
}
