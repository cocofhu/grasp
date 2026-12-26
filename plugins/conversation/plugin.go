package conversation

import (
	"context"

	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/conversation/notification"
	"github.com/cocofhu/grasp/plugins/conversation/platformstatus"
	statusapi "github.com/cocofhu/grasp/plugins/conversation/platformstatus/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	records "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	"github.com/cocofhu/grasp/plugins/conversation/reporting"
	ledgerqueries "github.com/cocofhu/grasp/plugins/identity/usage/api/queries"
)

type Inputs struct {
	Context            context.Context
	MaxConcurrentTurns int               `cap:"engine.max-concurrent-turns"`
	Storage            Storage           `cap:"storage"`
	Wakeups            turnqueue.Wakeups `cap:"queue.wakeups" optional:"true"`
}

type Outputs struct {
	Reporting           *reporting.Service `cap:"conversation.reporting"`
	PlatformStatus      statusapi.Reader
	Queues              *turnqueue.PendingStore
	ExecutionRecords    *turnqueue.ExecutionRecords
	ProjectSessions     api.ProjectSessions
	FileDeliveryReplies api.FileDeliveryReplies
	Notifications       *notification.Service                           `cap:"conversation.notifications"`
	ArtifactPins        api.ArtifactPins                                `cap:"conversation.artifact-pins"`
	ArtifactSessions    func(context.Context, string) clause.Expression `cap:"conversation.artifact-sessions"`
	LockSession         func(context.Context, string) error             `cap:"conversation.lock-session"`
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	s, err := New(in.Context, in.MaxConcurrentTurns, in.Storage, in.Wakeups)
	if err != nil {
		return Outputs{}, err
	}
	db := in.Storage.Database()
	return Outputs{
		Reporting:        reporting.New(db),
		PlatformStatus:   platformstatus.New(ledgerqueries.ReaderFor(db), records.PlatformCounter(s.Records, s.Queues.StartedSessionIDs)),
		Queues:           s.Queues,
		ExecutionRecords: turnqueue.NewExecutionRecords(db),
		ProjectSessions:  s.Records, FileDeliveryReplies: records.NewFileDeliveryReplies(db),
		Notifications: s.Notifications,
		ArtifactPins:  s.Records, ArtifactSessions: s.Records.ArtifactSessions, LockSession: s.Records.LockSession,
	}, nil
}
