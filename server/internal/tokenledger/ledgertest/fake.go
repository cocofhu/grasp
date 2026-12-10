package ledgertest

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/tokenledger/api"
)

// Fake keeps operation receipts and their event projections in memory.
type Fake struct {
	mu       sync.RWMutex
	receipts map[string]memoryReceipt
	nextID   uint
}

type memoryReceipt struct {
	entry  api.Entry
	events []api.Event
	total  int64
}

// NewFake constructs an empty ledger for contract and caller tests.
func NewFake() *Fake {
	return &Fake{receipts: make(map[string]memoryReceipt)}
}

var (
	_ api.Reader = (*Fake)(nil)
	_ api.Writer = (*Fake)(nil)
)

func (f *Fake) Record(_ context.Context, entry api.Entry) {
	if entry.Usage != nil && entry.Usage.LedgerRecorded || entry.ID == "" && entry.Usage == nil && len(entry.ByModel) == 0 {
		return
	}
	if entry.ID == "" {
		entry.ID = rand.Text()
	}
	if entry.At.IsZero() {
		entry.At = time.Now().UTC()
	}
	reportID := fmt.Sprintf("%x", sha256.Sum256([]byte(string(entry.Source)+"\x00"+entry.ID)))
	events := projectEvents(entry, reportID)
	var total int64
	for _, event := range events {
		total += event.Total()
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if old, ok := f.receipts[reportID]; ok {
		reported, previouslyReported := len(events) > 0, len(old.events) > 0
		upgrades := !previouslyReported && reported || old.entry.Partial && (!entry.Partial || total > old.total)
		if !upgrades || previouslyReported && !reported {
			return
		}
		// A replacement updates the measurement and its current snapshot.
		metadata := old.entry
		metadata.At, metadata.Partial, metadata.Status = entry.At, entry.Partial, entry.Status
		metadata.WorkflowID, metadata.NodeType = entry.WorkflowID, entry.NodeType
		entry = metadata
	}
	entry.Usage, entry.ByModel = nil, nil
	for i := range events {
		f.nextID++
		events[i].ID = f.nextID
	}
	f.receipts[reportID] = memoryReceipt{entry: entry, events: events, total: total}
}

func projectEvents(entry api.Entry, reportID string) []api.Event {
	buckets := make(models.TokenUsageByModel, len(entry.ByModel))
	var covered models.TokenUsage
	for key, usage := range entry.ByModel {
		bucket := models.ModelTokenUsage{
			InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
			CacheReadTokens: usage.CacheReadTokens, CacheWriteTokens: usage.CacheWriteTokens,
			Source: models.ModelTokenUsageSource(usage.Source), Filled: usage.Filled,
		}
		part := bucket.AsTokenUsage()
		if !part.Valid() {
			return nil
		}
		buckets[key] = bucket
		models.AddTokenUsage(&covered, &part)
	}
	if entry.Usage != nil {
		usage := models.TokenUsage(*entry.Usage)
		if !usage.Valid() {
			return nil
		}
		remainder := models.ModelTokenUsage{
			InputTokens:      max(usage.InputTokens-covered.InputTokens, 0),
			OutputTokens:     max(usage.OutputTokens-covered.OutputTokens, 0),
			CacheReadTokens:  max(usage.CacheReadTokens-covered.CacheReadTokens, 0),
			CacheWriteTokens: max(usage.CacheWriteTokens-covered.CacheWriteTokens, 0),
			Source:           models.TokenUsageSourceUnknown,
		}
		if remainder.Total() > 0 {
			buckets = models.AddTokenUsageByModel(buckets,
				models.TokenUsageByModel{models.TokenUsageModelUnknown: remainder})
		}
	}
	status := entry.Status
	if status == api.StatusUnset {
		status = api.StatusOK
	}
	base := api.Event{
		ReportID: reportID, CreatedAt: entry.At, Source: entry.Source, Phase: entry.Phase, Status: status,
		WorkflowID: entry.WorkflowID, WorkflowName: entry.WorkflowName, RunID: entry.RunID, RunTitle: entry.RunTitle,
		NodeID: entry.NodeID, NodeType: entry.NodeType, ThreadID: entry.ThreadID, SandboxID: entry.SandboxID,
	}
	events := make([]api.Event, 0, len(buckets))
	for key, bucket := range buckets {
		if bucket.Total() <= 0 {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			key = models.TokenUsageModelUnknown
		}
		event := base
		event.ModelKey, event.ModelSource, event.ModelFilled = key, api.ModelSource(bucket.Source), bucket.Filled
		event.InputTokens, event.OutputTokens = bucket.InputTokens, bucket.OutputTokens
		event.CacheReadTokens, event.CacheWriteTokens = bucket.CacheReadTokens, bucket.CacheWriteTokens
		events = append(events, event)
	}
	if len(events) == 0 && (entry.Usage != nil || len(entry.ByModel) > 0) {
		base.ModelKey, base.ModelSource = models.TokenUsageModelUnknown, api.ModelSourceUnknown
		events = append(events, base)
	}
	return events
}

func (f *Fake) snapshot() []memoryReceipt {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return slices.Collect(maps.Values(f.receipts))
}

func (f *Fake) Events(ctx context.Context, filter api.EventFilter, cursor api.EventCursor) ([]api.Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	events := make([]api.Event, 0)
	for _, receipt := range f.snapshot() {
		for _, event := range receipt.events {
			if event.ID <= cursor.AfterID || filter.Since != nil && event.CreatedAt.Before(*filter.Since) ||
				len(filter.Sources) > 0 && !slices.Contains(filter.Sources, event.Source) {
				continue
			}
			events = append(events, event)
		}
	}
	slices.SortFunc(events, func(a, b api.Event) int { return cmp.Compare(a.ID, b.ID) })
	return events[:min(len(events), api.EventPageSize)], nil
}

func (f *Fake) Accounting(ctx context.Context, filter api.ReceiptFilter) (api.AccountingStatus, error) {
	if err := ctx.Err(); err != nil {
		return api.AccountingStatus{}, err
	}
	var out api.AccountingStatus
	for _, receipt := range f.snapshot() {
		if (len(receipt.events) == 0 || receipt.entry.Partial) && matchesReceipt(filter, receipt.entry) {
			out.IncompleteTurns++
		}
	}
	out.Incomplete = out.IncompleteTurns > 0
	return out, nil
}

func matchesReceipt(f api.ReceiptFilter, e api.Entry) bool {
	return (f.Since == nil || !e.At.Before(*f.Since)) &&
		(f.Through == nil || !e.At.After(*f.Through)) &&
		(len(f.Source) == 0 || e.Source == f.Source) &&
		(f.RunID == "" || e.RunID == f.RunID) &&
		(f.WorkflowID == "" || e.WorkflowID == f.WorkflowID) &&
		(f.NodeType == "" || e.NodeType == f.NodeType) &&
		(f.Phase == api.PhaseUnset || e.Phase == f.Phase) &&
		(f.Status == api.StatusUnset || e.Status == f.Status)
}

func (f *Fake) PlatformTotals(ctx context.Context, since, through time.Time) (api.Totals, error) {
	if err := ctx.Err(); err != nil {
		return api.Totals{}, err
	}
	var out api.Totals
	for _, receipt := range f.snapshot() {
		for _, event := range receipt.events {
			out.Reports++
			out.Cumulative += event.Total()
			if !event.CreatedAt.Before(since) && !event.CreatedAt.After(through) {
				out.Today += event.Total()
			}
		}
	}
	return out, nil
}

func (f *Fake) SourceTotals(ctx context.Context) ([]api.SourceTotal, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sources := make(map[api.Source]int64)
	for _, receipt := range f.snapshot() {
		for _, event := range receipt.events {
			sources[event.Source] += event.Total()
		}
	}
	var out []api.SourceTotal
	for _, source := range slices.Sorted(maps.Keys(sources)) {
		out = append(out, api.SourceTotal{Source: source, Total: sources[source]})
	}
	return out, nil
}

func (f *Fake) ThreadUsage(ctx context.Context, threadID string) (api.UsageByModel, error) {
	if err := ctx.Err(); err != nil {
		return api.UsageByModel{}, err
	}
	var out api.UsageByModel
	buckets := make(map[string]api.ModelUsage)
	for _, receipt := range f.snapshot() {
		if receipt.entry.Source == api.SourceSolo && receipt.entry.ThreadID == threadID {
			if len(receipt.events) > 0 {
				out.Reported++
			}
			if len(receipt.events) == 0 || receipt.entry.Partial {
				out.Incomplete++
			}
		}
		for _, event := range receipt.events {
			if event.Source != api.SourceSolo || event.ThreadID != threadID {
				continue
			}
			bucket := buckets[event.ModelKey]
			bucket.InputTokens += event.InputTokens
			bucket.OutputTokens += event.OutputTokens
			bucket.CacheReadTokens += event.CacheReadTokens
			bucket.CacheWriteTokens += event.CacheWriteTokens
			bucket.Filled = bucket.Filled || event.ModelFilled || event.ModelSource == api.ModelSourceBridge
			buckets[event.ModelKey] = bucket
		}
	}
	for _, key := range slices.Sorted(maps.Keys(buckets)) {
		out.Buckets = append(out.Buckets, api.ModelBucket{ModelKey: key, ModelUsage: buckets[key]})
	}
	return out, nil
}
