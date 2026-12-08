package tokenledger

import (
	"context"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/tokenledger/api"
	"github.com/cocofhu/grasp/internal/tokenledger/internal/app"
	"gorm.io/gorm"
)

// Module binds accounting to the database and its run lookup.
type Module struct {
	db       database.Handle
	lookup   api.RunLookup
	recorder *app.Recorder
}

func New(db *gorm.DB, lookup api.RunLookup) *Module {
	return &Module{db: database.NewHandle(db), lookup: lookup}
}

func (m *Module) Start(dir string) error {
	recorder, err := app.Start(m.db.For(context.Background()), dir, m.lookup)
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
	app.Record(m.db.For(context.Background()), entryFromAPI(entry), m.lookup)
}

func entryFromAPI(entry api.Entry) app.Entry {
	var buckets models.TokenUsageByModel
	if entry.ByModel != nil {
		buckets = make(models.TokenUsageByModel, len(entry.ByModel))
		for key, value := range entry.ByModel {
			buckets[key] = models.ModelTokenUsage{
				InputTokens: value.InputTokens, OutputTokens: value.OutputTokens,
				CacheReadTokens: value.CacheReadTokens, CacheWriteTokens: value.CacheWriteTokens,
				Source: models.ModelTokenUsageSource(value.Source), Filled: value.Filled,
			}
		}
	}
	return app.Entry{
		ID: entry.ID, Partial: entry.Partial, At: entry.At,
		Source: models.TokenLedgerSource(entry.Source), Phase: models.TokenLedgerPhase(entry.Phase), Status: models.TokenLedgerStatus(entry.Status),
		WorkflowID: entry.WorkflowID, WorkflowName: entry.WorkflowName,
		RunID: entry.RunID, RunTitle: entry.RunTitle,
		NodeID: entry.NodeID, NodeType: entry.NodeType, ThreadID: entry.ThreadID, SandboxID: entry.SandboxID,
		Usage: (*models.TokenUsage)(entry.Usage), ByModel: buckets,
	}
}
