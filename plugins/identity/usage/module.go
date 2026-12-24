package tokenledger

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/usage/api"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/identity/usage/internal/app"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

// Module binds accounting to the database.
type Module struct {
	db       database.Handle
	recorder *app.Recorder
}

func New(db *gorm.DB) *Module {
	return &Module{db: database.NewHandle(db)}
}

func (m *Module) Start(bucket objectstore.Bucket) error {
	recorder, err := app.Start(m.db.For(context.Background()), bucket)
	if err != nil {
		return err
	}
	m.recorder = recorder
	return nil
}

func (m *Module) Stop() {
	if m.recorder != nil {
		m.recorder.Close()
	}
}

func (m *Module) Writer() api.Writer { return m }

func (m *Module) Record(_ context.Context, entry api.Entry) {
	// Ledger writes keep the bound database context. The durable recorder owns
	// the timeout for journaled writes and replay.
	app.Record(m.db.For(context.Background()), usageReportFromEntry(entry))
}

func usageReportFromEntry(entry api.Entry) app.UsageReport {
	var buckets tokens.TokenUsageByModel
	if entry.ByModel != nil {
		buckets = make(tokens.TokenUsageByModel, len(entry.ByModel))
		for key, value := range entry.ByModel {
			buckets[key] = tokens.ModelTokenUsage{
				InputTokens: value.InputTokens, OutputTokens: value.OutputTokens,
				CacheReadTokens: value.CacheReadTokens, CacheWriteTokens: value.CacheWriteTokens,
				Source: tokens.ModelTokenUsageSource(value.Source), Filled: value.Filled,
			}
		}
	}
	return app.UsageReport{
		ID: entry.ID, Partial: entry.Partial, At: entry.At,
		Source: tokens.TokenLedgerSource(entry.Source), Phase: tokens.TokenLedgerPhase(entry.Phase), Status: tokens.TokenLedgerStatus(entry.Status),
		SessionID: entry.SessionID, SandboxID: entry.SandboxID,
		Usage: (*tokens.TokenUsage)(entry.Usage), ByModel: buckets,
	}
}
