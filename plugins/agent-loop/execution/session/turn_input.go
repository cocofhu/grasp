package session

import (
	"context"
	"errors"
	"time"

	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/agent-loop/chatcmd"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	captureapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// Ordinary turns carry only the requested input. A rebuilt Runtime has no
// native conversation, so the first successful turn restores its own context.
func (s *Service) buildTurnInput(sessionID string, q *conversationTurn, refs []chatref.Reference, prep conversationTurnPrep) conversationops.TurnInput {
	row := prep.row
	l := i18n.EN
	text := q.Text
	if q.Command.Name == chatcmd.Skill {
		text = q.Command.Prompt
	}
	prompt := text
	if len(q.Annotations) > 0 {
		prompt = messageapi.RenderAnnotatedPrompt(l, text, q.Annotations)
	}
	if block := s.References.RenderBlock(l, refs); block != "" {
		prompt = block + "\n\n" + prompt
	}
	in := conversationops.TurnInput{Images: q.Images}
	if q.Command.Name == chatcmd.Skill {
		configRoot, err := s.skillConfigRoot(prep)
		if err != nil {
			in.Err = err
			return in
		}
		prompt = chatcmd.WithSkill(l, configRoot, q.Command.Skill, prompt)
	}
	in.ResetContext = row.ContextResetPending != ""
	if row.ContextResetPending == chatcmd.Compact || row.ContextResetPending == messageapi.ContextRestore {
		header := agentloopmsg.ConversationCompactHeader
		if row.ContextResetPending == messageapi.ContextRestore {
			header = agentloopmsg.ConversationRestoreHeader
		}
		pre, images, err := s.contextPreambleChecked(l, sessionID, q.ID, i18n.Text(l, header, nil), row.ContextID, true)
		if err != nil {
			in.Err = err
			return in
		}
		if pre != "" {
			prompt = pre + i18n.Text(l, agentloopmsg.ConversationTurnLabel, nil) + prompt
		}
		in.Images = append(in.Images, images...)
	}
	in.Prompt = prompt
	return in
}

// conversationSkills lists the managed Agent and shared skills staged by BuildConfigHome.
func conversationSkills(files []agentapi.AgentFile) []string {
	return chatcmd.SkillNames(agentapi.FilePaths(files))
}

func (s *Service) configuredSkillNames(agentName string) []string {
	if s.agents != nil {
		if agent, ok := s.agents.Get(agentName); ok {
			return conversationSkills(s.sbx.EffectiveAgent(agent).Files)
		}
	}
	return nil
}

func (s *Service) skillConfigRoot(prep conversationTurnPrep) (string, error) {
	agent, err := s.selection.Agent(prep.row)
	if err != nil {
		return "", err
	}
	return gateway.ChatConfigRoot(prep.row.ChatID, agent.Layout.ConfigRoot), nil
}

func (s *Service) prepareConversationCommand(agentName string, turn *conversationTurn, hasReferences bool) error {
	return conversationops.PrepareCommand(turn, hasReferences, func() []string {
		return s.configuredSkillNames(agentName)
	})
}

func (c *conversationChat) executeContextCommand(ctx context.Context, turn *conversationTurn, started time.Time) error {
	row, err := c.svc.Load(c.id)
	if err != nil {
		return err
	}
	if err := c.svc.authorize(ctx, row.UserID); err != nil {
		return err
	}
	if err := c.svc.checkSender(ctx, c.id, turn); err != nil {
		return err
	}
	return c.svc.WriteContextChange(ctx, c.id, conversationapi.ContextChange{
		Admitted: turn.ClientMessageID != "", TurnID: turn.ID, Claim: turn.Claim, Text: turn.Text,
		Pending: turn.Command.Name, NewContext: turn.Command.Name == chatcmd.New,
	}, started)
}

func (s *Service) beginWorkspaceChanges(ctx context.Context, prep conversationTurnPrep, _ string) func(bool) {
	return s.workspaceCapture(ctx, prep, true)
}

func (s *Service) workspaceCapture(ctx context.Context, prep conversationTurnPrep, initialize bool) func(bool) {
	if s.sbx == nil || s.sbx.WorkspaceCaptureBinder() == nil {
		return func(bool) {}
	}
	scope := captureapi.SpaceScope(prep.row.SpaceID, prep.row.ID, prep.row.Repos)
	if len(scope.Repos) == 0 {
		return func(bool) {}
	}
	sb, err := s.sbx.AttachResident(ctx, prep.sandboxID)
	if err != nil {
		return func(bool) {}
	}
	copy := *sb
	copy.WorkspaceDir = workspaceapi.GuestDir(copy.WorkspaceDir, prep.row.WorkDir)
	sb = &copy
	capture := s.sbx.WorkspaceCaptureBinder()(sb)
	if initialize {
		capture.Initialize(ctx, scope)
	}
	return func(bool) {
		if !errors.Is(context.Cause(ctx), messageapi.ErrExecutionLost) {
			capture.Finish(ctx, scope)
		}
	}
}

func (s *Service) contextPreambleChecked(l i18n.Tag, sessionID, exceptMsgID, header, contextID string, compact bool) (string, []blob.PromptImage, error) {
	return history.ContextPreamble(s.Records, l, sessionID, exceptMsgID, header, contextID, compact, s.References.RenderIndex)
}
