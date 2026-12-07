package sandboxgw

import (
	"context"
	"encoding/json"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxgw/acp"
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
	EventLogPageResult    = acp.EventLogPageResult
	EventLogReader        = acp.EventLogReader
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
	ErrConnClosed         = acp.ErrConnClosed
	ErrChatIdle           = acp.ErrChatIdle
	ErrAgentStuck         = acp.ErrAgentStuck
	ErrSandboxTurnTimeout = acp.ErrSandboxTurnTimeout
	ErrTooManyChats       = acp.ErrTooManyChats
)

// NewACPClient prepares a sandbox bridge client. Connect opens the connection.
func NewACPClient(host string, port int) *ACPClient {
	return acp.NewACPClient(host, port)
}

func WithUserChatCommand(ctx context.Context) context.Context {
	return acp.WithUserChatCommand(ctx)
}

func WithSoloChat(ctx context.Context) context.Context {
	return acp.WithSoloChat(ctx)
}

// WaitForACPReady waits for the bridge to serve an authenticated ACP session.
func WaitForACPReady(ctx context.Context, host string, port int, password string, maxWait time.Duration) error {
	return acp.WaitForACPReady(ctx, host, port, password, maxWait)
}

func GetChatModelSettings(ctx context.Context, host string, port int, password string) (ChatModelSettings, error) {
	return acp.GetChatModelSettings(ctx, host, port, password)
}

func GetChatModelSettingsFor(ctx context.Context, host string, port int, password, chat string) (ChatModelSettings, error) {
	return acp.GetChatModelSettingsFor(ctx, host, port, password, chat)
}

func SetChatModel(ctx context.Context, host string, port int, password, model string) (resumed bool, err error) {
	return acp.SetChatModel(ctx, host, port, password, model)
}

func SetChatModelSettings(ctx context.Context, host string, port int, password, model, effort string, tier *string) (resumed bool, err error) {
	return acp.SetChatModelSettings(ctx, host, port, password, model, effort, tier)
}

func SetChatModelSettingsFor(ctx context.Context, host string, port int, password, chat, model, effort string, tier *string) (resumed bool, err error) {
	return acp.SetChatModelSettingsFor(ctx, host, port, password, chat, model, effort, tier)
}

func CreateChat(ctx context.Context, host string, port int, password, title string) (string, error) {
	return acp.CreateChat(ctx, host, port, password, title)
}

func DeleteChat(ctx context.Context, host string, port int, password, chatID string) error {
	return acp.DeleteChat(ctx, host, port, password, chatID)
}

func GetDesktopStatus(ctx context.Context, host string, port int, password string) (DesktopStatus, error) {
	return acp.GetDesktopStatus(ctx, host, port, password)
}

func SetDesktopControl(ctx context.Context, host string, port int, password, holder, client string) (DesktopStatus, error) {
	return acp.SetDesktopControl(ctx, host, port, password, holder, client)
}

func NewEventLogReader(host string, port int, password string) *EventLogReader {
	return acp.NewEventLogReader(host, port, password)
}

func FetchEventLogLastTurnWithPassword(ctx context.Context, l lang.Tag, host string, port int, password string) (*ChatResult, string, error) {
	return acp.FetchEventLogLastTurnWithPassword(ctx, l, host, port, password)
}

func FetchEventLogPageWithPassword(ctx context.Context, host string, port int, cursor string, limit int, password string) (*EventLogPageResult, error) {
	return acp.FetchEventLogPageWithPassword(ctx, host, port, cursor, limit, password)
}

func AggregateFrames(l lang.Tag, frames []json.RawMessage) []models.AcpEvent {
	return acp.AggregateFrames(l, frames)
}

func AggregateLastTurnFrames(l lang.Tag, frames []json.RawMessage) []models.AcpEvent {
	return acp.AggregateLastTurnFrames(l, frames)
}

func FramesAfterLastPromptBegin(frames []json.RawMessage) []json.RawMessage {
	return acp.FramesAfterLastPromptBegin(frames)
}

func SplitFramesByPromptBegin(frames []json.RawMessage) [][]json.RawMessage {
	return acp.SplitFramesByPromptBegin(frames)
}

func FirstTurnFrames(frames []json.RawMessage) ([]json.RawMessage, bool) {
	return acp.FirstTurnFrames(frames)
}

func MergeAttemptUsage(previous, current *ChatResult) *ChatResult {
	return acp.MergeAttemptUsage(previous, current)
}

func NewReply(l lang.Tag) *Reply {
	return acp.NewReply(l)
}

func ToolSummary(raw json.RawMessage) string {
	return acp.ToolSummary(raw)
}
