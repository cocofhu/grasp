package conversationtest

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

type postgresRecords struct{ conversation.Records }

var _ Records = postgresRecords{}

func (db postgresRecords) CreateSession(record *api.SessionRecord) error {
	row := api.Session{
		ID: record.ID, UserID: record.UserID, Title: record.Title, AgentName: record.AgentName,
		InitialModelID: record.InitialModelID, InitialConfigurationID: record.InitialConfigurationID,
		CurrentModelID: record.CurrentModelID, CurrentConfigurationID: record.CurrentConfigurationID,
		CurrentReasoningEffort: record.ReasoningEffort, CurrentServiceTier: record.ServiceTier,
		Repos: record.Repos, SandboxID: record.SandboxID, Status: sessionstate.Status(record.Status), Error: record.Error,
		Restarts: record.Restarts, LastActiveAt: record.LastActiveAt, ClosedAt: record.ClosedAt,
		CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt,
	}
	if err := db.Records.CreateSession(&row); err != nil {
		return err
	}
	*record = conversation.PresentSession(&row)
	return nil
}

func (db postgresRecords) Require(id, user string) (*api.SessionRecord, error) {
	row, err := db.Records.Require(id, user)
	if err != nil {
		return nil, err
	}
	record := conversation.PresentSession(row)
	return &record, nil
}

func (db postgresRecords) ListOwned(user string, activeOnly bool) ([]api.SessionRecord, error) {
	rows, err := db.Records.ListOwned(user, activeOnly)
	if err != nil {
		return nil, err
	}
	records := make([]api.SessionRecord, len(rows))
	for i := range rows {
		records[i] = conversation.PresentSession(&rows[i])
	}
	return records, nil
}

func (db postgresRecords) Messages(id, user string) ([]api.Message, error) {
	rows, err := db.Records.Messages(id, user)
	return conversation.PresentMessages(rows), err
}

func (db postgresRecords) ReadMessagePage(id, user, before string, limit int) ([]api.Message, bool, error) {
	rows, older, err := db.Records.ReadMessagePage(id, user, before, limit)
	return conversation.PresentMessages(rows), older, err
}

func TestConversationRecordsContract(t *testing.T) {
	t.Run("postgres", func(t *testing.T) {
		RunContract(t, openPostgresRecords)
	})
	t.Run("memory", func(t *testing.T) {
		RunContract(t, func(_ *testing.T, seed Seed) Records { return NewFake(seed) })
	})
}

func openPostgresRecords(t *testing.T, seed Seed) Records {
	t.Helper()
	db := databasetest.Temporary(t)
	records := postgresRecords{conversation.NewRecords(db)}
	for _, session := range seed.Sessions {
		if err := records.CreateSession(&session); err != nil {
			t.Fatal(err)
		}
	}
	for _, message := range seed.Messages {
		row := conversationschema.ConversationMessage{
			ID: message.ID, SessionID: message.SessionID, Role: messageapi.ConversationMessageRole(message.Role),
			Content: message.Content, CreatedAt: message.CreatedAt,
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return records
}
