package session

import (
	"context"
	"path"
	"time"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/chatcmd"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/conversationops"
	"github.com/cocofhu/grasp/internal/history"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	changes "github.com/cocofhu/grasp/internal/workspacechanges/api/capture"
)

// Only explicit references, commands, annotations and attachments enter the prompt.
func (s *ConversationService) buildTurnInput(sessionID string, q *conversationTurn, refs []models.MessageReference, prep conversationTurnPrep) conversationops.TurnInput {
	row := prep.row
	l := row.Language()
	text := q.Text
	if q.Command.Name == chatcmd.Skill {
		text = q.Command.Prompt
	}
	prompt := text
	if len(q.Annotations) > 0 {
		prompt = models.RenderAnnotatedPrompt(l, text, q.Annotations)
	}
	if block := s.renderReferenceBlock(l, refs); block != "" {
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
	if row.ContextResetPending == chatcmd.Compact {
		pre, images, err := s.contextPreambleChecked(l, sessionID, q.ID, prompts.Text(l, prompts.ConversationCompactHeader, nil), row.ContextID, true)
		if err != nil {
			s.RecordConversationPromptFailure(q.ID, prompts.StoredFailureText(l, err))
			in.Err = err
			return in
		}
		if pre != "" {
			prompt = pre + prompts.Text(l, prompts.ConversationTurnLabel, nil) + prompt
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

func (s *ConversationService) configuredSkillNames(agentName string) []string {
	if s.agents != nil {
		if agent, ok := s.agents.Get(agentName); ok {
			return conversationSkills(s.sbx.EffectiveAgent(agent).Files)
		}
	}
	return nil
}

func (s *ConversationService) skillConfigRoot(prep conversationTurnPrep) (string, error) {
	agent, err := s.sessionAgent(prep.row)
	if err != nil {
		return "", err
	}
	return sandbox.ChatConfigRoot(prep.row.ChatID, agent.Layout.ConfigRoot), nil
}

func (s *ConversationService) prepareConversationCommand(agentName string, turn *conversationTurn, hasReferences bool) error {
	return conversationops.PrepareCommand(turn, hasReferences, func() []string {
		return s.configuredSkillNames(agentName)
	})
}

func (c *conversationChat) executeContextCommand(ctx context.Context, turn *conversationTurn, started time.Time) error {
	return c.svc.WriteContextChange(ctx, c.id, conversationapi.ContextChange{
		TurnID: turn.ID, Text: turn.Text, Pending: turn.Command.Name, NewContext: turn.Command.Name == chatcmd.New,
	}, started)
}

func (s *ConversationService) beginWorkspaceChanges(ctx context.Context, prep conversationTurnPrep, turnID string) func(bool) {
	if s.sbx == nil || s.sbx.WorkspaceCaptureBinder() == nil {
		return func(bool) {}
	}
	scope := changes.SpaceScope(prep.row.SpaceID, prep.row.ID, prep.row.Repos)
	if len(scope.Repos) == 0 {
		return func(bool) {}
	}
	sb, err := s.sbx.AttachResident(ctx, prep.sandboxID)
	if err != nil {
		return func(bool) {}
	}
	copy := *sb
	copy.WorkspaceDir = path.Join(copy.WorkspaceDir, prep.row.WorkDir)
	sb = &copy
	capture := s.sbx.WorkspaceCaptureBinder().For(sb)
	capture.Initialize(ctx, scope)
	return func(bool) { capture.Finish(ctx, scope) }
}

func (s *ConversationService) contextPreambleChecked(l lang.Tag, sessionID, exceptMsgID, header, contextID string, compact bool) (string, []models.PromptImage, error) {
	return history.ContextPreamble(s.Records, l, sessionID, exceptMsgID, header, contextID, compact, s.renderReferenceIndex)
}
