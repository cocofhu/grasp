package solotest

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/cocofhu/grasp/internal/solo/api"
)

type sqliteRecords struct{ *solo.Records }

var _ Records = sqliteRecords{}

func (db sqliteRecords) CreateSession(record *api.SessionRecord) error {
	row := models.SoloSession{
		ID: record.ID, UserID: record.UserID, Title: record.Title, AgentName: record.AgentName,
		AgentLanguage: record.AgentLanguage, InitialModelID: record.InitialModelID, InitialConfigurationID: record.InitialConfigurationID,
		CurrentModelID: record.CurrentModelID, CurrentModelSet: record.CurrentModelSet, CurrentConfigurationID: record.CurrentConfigurationID,
		CurrentReasoningEffort: record.ReasoningEffort, CurrentServiceTier: record.ServiceTier, ModelNotice: record.ModelNotice,
		Repos: record.Repos, SandboxID: record.SandboxID, Status: models.SoloStatus(record.Status), Error: record.Error,
		KeepAlive: record.KeepAlive, Restarts: record.Restarts, LastActiveAt: record.LastActiveAt, ClosedAt: record.ClosedAt,
		CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt,
	}
	if err := db.Records.CreateSession(&row); err != nil {
		return err
	}
	*record = solo.PresentSession(&row)
	return nil
}

func (db sqliteRecords) Require(id, user string) (*api.SessionRecord, error) {
	row, err := db.Records.Require(id, user)
	if err != nil {
		return nil, err
	}
	record := solo.PresentSession(row)
	return &record, nil
}

func (db sqliteRecords) ListOwned(user string, activeOnly bool) ([]api.SessionRecord, error) {
	rows, err := db.Records.ListOwned(user, activeOnly)
	if err != nil {
		return nil, err
	}
	records := make([]api.SessionRecord, len(rows))
	for i := range rows {
		records[i] = solo.PresentSession(&rows[i])
	}
	return records, nil
}

func (db sqliteRecords) Messages(id, user string) ([]api.Message, error) {
	rows, err := db.Records.Messages(id, user)
	return solo.PresentMessages(rows), err
}

func (db sqliteRecords) ReadMessagePage(id, user, before string, limit int) ([]api.Message, bool, error) {
	rows, older, err := db.Records.ReadMessagePage(id, user, before, limit)
	return solo.PresentMessages(rows), older, err
}

func TestSoloRecordsContract(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) {
		RunContract(t, openSQLiteRecords)
	})
	t.Run("memory", func(t *testing.T) {
		RunContract(t, func(_ *testing.T, seed Seed) Records { return NewFake(seed) })
	})
}

func openSQLiteRecords(t *testing.T, seed Seed) Records {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "solo.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(db); err != nil {
			t.Error(err)
		}
	})
	records := sqliteRecords{solo.NewRecords(db)}
	for _, session := range seed.Sessions {
		if err := records.CreateSession(&session); err != nil {
			t.Fatal(err)
		}
	}
	for _, message := range seed.Messages {
		row := models.SoloMessage{
			ID: message.ID, SessionID: message.SessionID, Role: models.SoloMessageRole(message.Role),
			Content: message.Content, CreatedAt: message.CreatedAt,
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return records
}
