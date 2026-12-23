package gateway

import (
	"context"
	"encoding/json"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/acp"
)

// The gateway client uses the bridge package for the ACP data plane. These
// aliases keep its existing client, frame, and error types at the call sites.
type (
	ACPClient             = acp.ACPClient
	ACPCommand            = acp.ACPCommand
	ACPPlan               = acp.ACPPlan
	ACPPlanEntry          = acp.ACPPlanEntry
	ACPSessionUpdate      = acp.ACPSessionUpdate
	ACPStopReason         = acp.ACPStopReason
	ACPToolCall           = acp.ACPToolCall
	BridgeSession         = acp.BridgeSession
	BridgeState           = acp.BridgeState
	ChatHTTPError         = acp.ChatHTTPError
	ChatModelOption       = acp.ChatModelOption
	ChatModelSettings     = acp.ChatModelSettings
	ChatResult            = acp.ChatResult
	ChatSegment           = acp.ChatSegment
	ChatStep              = acp.ChatStep
	DesktopClipboardState = acp.DesktopClipboardState
	DesktopStatus         = acp.DesktopStatus
	Liveness              = acp.Liveness
	Reply                 = acp.Reply
	ReplyTool             = acp.ReplyTool
	SteerStatus           = acp.SteerStatus
)

const (
	ACPStopUnset     = acp.ACPStopUnset
	ACPStopEndTurn   = acp.ACPStopEndTurn
	ACPStopRefusal   = acp.ACPStopRefusal
	MaxTimelineSteps = acp.MaxTimelineSteps
	SteerDelivered   = acp.SteerDelivered
	SteerDeclined    = acp.SteerDeclined
	SteerUnsupported = acp.SteerUnsupported
	SteerNoTurn      = acp.SteerNoTurn
	SteerFailed      = acp.SteerFailed
)

var (
	ErrResumePending      = acp.ErrResumePending
	ErrTurnUnavailable    = acp.ErrTurnUnavailable
	ErrConnClosed         = acp.ErrConnClosed
	ErrChatIdle           = acp.ErrChatIdle
	ErrAgentStuck         = acp.ErrAgentStuck
	ErrSandboxTurnTimeout = acp.ErrSandboxTurnTimeout
)

// WithSteerIntent binds the input to the persisted operation and waiter.
func WithSteerIntent(ctx context.Context, target, item string) context.Context {
	return acp.WithSteerIntent(ctx, target, item)
}

// DeliveredSteer reads the original waiter ID from a matching delivery event.
func DeliveredSteer(raw json.RawMessage, target string) string {
	return acp.DeliveredSteer(raw, target)
}

// WithCancelOnResume restricts a saved cancellation to its original operation.
func WithCancelOnResume(ctx context.Context) context.Context { return acp.WithCancelOnResume(ctx) }

// WithDispatchCheck verifies queue ownership at the ACP write boundary.
func WithDispatchCheck(ctx context.Context, check func() error) context.Context {
	return acp.WithDispatchCheck(ctx, check)
}

// WithExecution binds a stable operation ID and a database-issued fence.
func WithExecution(ctx context.Context, id string, epoch int64) context.Context {
	return acp.WithExecution(ctx, id, epoch)
}

// ExecutionIdentity returns the operation and session fence for a managed turn.
func ExecutionIdentity(ctx context.Context) (string, int64) {
	return acp.ExecutionIdentity(ctx)
}

// NewACPClient prepares a sandbox bridge client. Connect opens the connection.
func NewACPClient(host string, port int) *ACPClient {
	return acp.NewACPClient(host, port)
}

// WaitForACPReady waits for the bridge to serve an authenticated ACP session.
func WaitForACPReady(ctx context.Context, host string, port int, password string, maxWait time.Duration) error {
	return acp.WaitForACPReady(ctx, host, port, password, maxWait)
}

func GetChatModelSettings(ctx context.Context, host string, port int, password string) (ChatModelSettings, error) {
	return acp.GetChatModelSettings(ctx, host, port, password)
}

func GetDesktopStatus(ctx context.Context, host string, port int, password string) (DesktopStatus, error) {
	return acp.GetDesktopStatus(ctx, host, port, password)
}

func SetDesktopControl(ctx context.Context, host string, port int, password, holder, client string) (DesktopStatus, error) {
	return acp.SetDesktopControl(ctx, host, port, password, holder, client)
}

func AggregateFrames(frames []json.RawMessage) []message.AcpEvent {
	return acp.AggregateFrames(frames)
}

func MergeAttemptUsage(previous, current *ChatResult) *ChatResult {
	return acp.MergeAttemptUsage(previous, current)
}

func NewReply() *Reply {
	return acp.NewReply()
}
