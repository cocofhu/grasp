package sandboxops

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/chatcmd"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// GuestChat is the preview transport's isolated chat service.
type GuestChat interface {
	Open(ctx context.Context, target sandboxapi.GuestTarget) (*sandbox.ACPClient, func(), error)
	SkillPrompt(target sandboxapi.GuestTarget, name, prompt string) (string, error)
	Execution(ctx context.Context, target sandboxapi.GuestTarget, chatID string) *models.ChatExecution
	Chat(ctx context.Context, target sandboxapi.GuestTarget, runID, nodeID string, client *sandbox.ACPClient, prompt string, files []models.PromptImage, onProgress func(*sandbox.ChatResult)) (*sandbox.ChatResult, error)
}

// GuestAgent preserves the raw Agent layout and reads effective settings on demand.
type GuestAgent struct {
	WorkspaceDir     string
	Backend          clicatalog.Backend
	ConfiguredSkills func() []string
	ConfigRoot       func() string
}

// GuestPorts connect the guest use cases to the existing sandbox owners.
type GuestPorts struct {
	ACPConnection func(ctx context.Context, id uint) (host string, port int, password string, err error)
	FindAgent     func(profile string) (GuestAgent, bool)
	LiveConfig    func(id uint) (home, configRoot string)
	Language      func(sandboxapi.GuestTarget) lang.Tag
	ModelSettings func(ctx context.Context, id uint, chat ...string) (sandbox.ChatModelSettings, error)
	RecordTurn    func(ctx context.Context, target sandboxapi.GuestTarget, runID, nodeID string, result *sandbox.ChatResult, err error)
}

// Guest runs isolated preview chats on the existing sandbox connection.
type Guest struct {
	manager *sandbox.Manager
	ports   GuestPorts
}

func NewGuest(manager *sandbox.Manager, ports GuestPorts) *Guest {
	return &Guest{manager: manager, ports: ports}
}

func (g *Guest) SkillPrompt(target sandboxapi.GuestTarget, name, prompt string) (string, error) {
	agent, ok := g.ports.FindAgent(target.Profile)
	if !ok {
		return "", chatcmd.UnknownSkill(name)
	}
	home, root := g.ports.LiveConfig(target.ID)
	if home != "" {
		if !chatcmd.InstalledSkill(name, home) {
			return "", chatcmd.UnknownSkill(name)
		}
	} else if !slices.Contains(agent.ConfiguredSkills(), name) {
		return "", chatcmd.UnknownSkill(name)
	}
	if root == "" {
		root = agent.ConfigRoot()
	}
	return chatcmd.WithSkill(g.ports.Language(target), root, name, prompt), nil
}

// Open creates a separate Agent chat inside the preview's existing sandbox.
// The visitor shares the workspace but never reads the default chat.
func (g *Guest) Open(ctx context.Context, target sandboxapi.GuestTarget) (*sandbox.ACPClient, func(), error) {
	if g.manager == nil {
		return nil, nil, errors.New("preview sandbox unavailable")
	}
	host, port, password, err := g.ports.ACPConnection(ctx, target.ID)
	if err != nil {
		return nil, nil, err
	}
	chatID, err := sandbox.CreateChat(ctx, host, port, password, "Preview visitor")
	if err != nil {
		return nil, nil, err
	}
	cwd := g.manager.WorkspaceDir
	if agent, ok := g.ports.FindAgent(target.Profile); ok && agent.WorkspaceDir != "" {
		cwd = agent.WorkspaceDir
	}
	client := sandbox.NewACPClient(host, port).WithPassword(password).WithChat(chatID).WithLanguage(g.ports.Language(target)).
		WithSession(cwd, nil).WithIdleTimeout(2 * time.Minute)
	closeChat := func() {
		client.Close()
		_ = sandbox.DeleteChat(context.Background(), host, port, password, chatID)
	}
	if err := client.Connect(ctx); err != nil {
		closeChat()
		return nil, nil, err
	}
	return client, closeChat, nil
}

// Execution returns the route of the next visitor turn.
func (g *Guest) Execution(ctx context.Context, target sandboxapi.GuestTarget, chatID string) *models.ChatExecution {
	execution := &models.ChatExecution{AgentName: target.Profile}
	if agent, ok := g.ports.FindAgent(target.Profile); ok {
		execution.Backend = agent.Backend
	}
	if current, err := g.ports.ModelSettings(ctx, target.ID, chatID); err == nil {
		execution.ModelID = current.Selected
		if execution.ModelID == "" {
			execution.ModelID = current.Default
		}
	}
	return execution
}

// Chat runs one visitor turn with transient attachments and records usage for its owner.
func (g *Guest) Chat(ctx context.Context, target sandboxapi.GuestTarget, runID, nodeID string, client *sandbox.ACPClient, prompt string, files []models.PromptImage, onProgress func(*sandbox.ChatResult)) (*sandbox.ChatResult, error) {
	if len(files) > 0 {
		store := blob.NewMemory()
		var err error
		files, err = blob.IngestPromptImages(ctx, store, files)
		if err != nil {
			return nil, err
		}
		client.WithBlobs(store)
		defer client.WithBlobs(nil)
	}
	result, err := client.ChatStreamResult(ctx, prompt, files, onProgress)
	g.ports.RecordTurn(ctx, target, runID, nodeID, result, err)
	return result, err
}
