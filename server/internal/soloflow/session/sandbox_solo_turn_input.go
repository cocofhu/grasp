package session

import (
	"context"
	"slices"
	"time"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/chatcmd"
	"github.com/cocofhu/grasp/internal/history"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
	"github.com/cocofhu/grasp/internal/soloflow"
	"github.com/cocofhu/grasp/internal/workspacechanges"
)

// buildTurnInput renders the prompt: annotations, pinned references and, when
// the coding agent lost its own history, a context preamble of the dialogue.
func (s *SoloService) buildTurnInput(sessionID string, q *soloTurn, refs []models.MessageReference, prep soloTurnPrep) soloflow.TurnInput {
	row := prep.row
	l := row.Language()
	text := q.Text
	if q.Command.Name == chatcmd.Skill {
		text = q.Command.Prompt
	}
	prompt := text
	if len(q.Annotations) > 0 {
		prompt = models.RenderAnnotatedPrompt(l, text, q.Annotations)
	} else if prompt == "" && len(q.Images) > 0 {
		prompt = prompts.Text(l, prompts.SoloAttachmentsPrompt, nil)
	} else if prompt == "" && (q.Command.Name != chatcmd.Skill || len(refs) > 0) {
		prompt = prompts.Text(l, prompts.SoloReferencesPrompt, nil)
	}
	if block := s.renderReferenceBlock(l, refs); block != "" {
		prompt = block + "\n\n" + prompt
	}
	if q.Instruction != "" {
		prompt = q.Instruction + "\n\n" + prompt
	}
	// Variable attachments belong to the instruction, not the visible transcript.
	in := soloflow.TurnInput{Images: slices.Concat(q.InstructionImages, q.Images)}
	if q.Command.Name == chatcmd.Skill {
		configRoot, err := s.skillConfigRoot(prep)
		if err != nil {
			in.Err = err
			return in
		}
		prompt = chatcmd.WithSkill(l, configRoot, q.Command.Skill, prompt)
	}
	// A recreated sandbox still uses the restart summary. A model switch only
	// restarts the coding agent, so it must not claim the sandbox or the
	// repository was rebuilt.
	var pre string
	in.UsedPreamble = row.ContextResetPending != ""
	if row.ContextResetPending == chatcmd.Compact || row.NeedsPreamble || prep.switched || row.ModelContextPending || row.ResumeContextPending || row.SessionContextPending {
		header := prompts.SoloModelHeader
		if row.NeedsPreamble {
			header = prompts.SoloRestartHeader
		} else if row.ResumeContextPending {
			header = prompts.SoloResumeHeader
		} else if row.ContextResetPending == chatcmd.Compact {
			header = prompts.SoloCompactHeader
		} else if row.SessionContextPending && !prep.switched && !row.ModelContextPending {
			header = prompts.SoloSessionResetHeader
		} else if prep.switched && !row.ModelContextPending && (row.CurrentReasoningEffort != row.AppliedReasoningEffort || row.CurrentServiceTier != row.AppliedServiceTier) && chatModelID(row) == appliedChatModelID(row) && chatConfigurationID(row) == appliedChatConfigurationID(row) {
			header = prompts.SoloSettingsHeader
		}
		var history []models.PromptImage
		pre, history, in.Err = s.contextPreambleChecked(l, sessionID, q.ID, prompts.Text(l, header, nil), row.ContextID, row.ContextResetPending == chatcmd.Compact)
		if len(history) > 0 {
			in.Images = append(in.Images, history...)
		}
		if in.Err != nil {
			s.RecordSoloPromptFailure(q.ID, prompts.StoredFailureText(l, in.Err))
		}
		in.UsedPreamble = true
	}
	if pre != "" {
		prompt = pre + prompts.Text(l, prompts.SoloTurnLabel, nil) + prompt
	}
	in.Prompt = prompt
	return in
}

// soloSkills lists the managed Agent and shared skills staged by BuildConfigHome.
func soloSkills(files []agentapi.AgentFile) []string {
	return chatcmd.SkillNames(agentapi.FilePaths(files))
}

func (s *SoloService) configuredSkillNames(agentName string) []string {
	if s.agents != nil {
		if agent, ok := s.agents.Get(agentName); ok {
			return soloSkills(s.sbx.EffectiveAgent(agent).Files)
		}
	}
	return nil
}

func (s *SoloService) skillConfigRoot(prep soloTurnPrep) (string, error) {
	var configRoot string
	if s.sbx != nil {
		configRoot = s.sbx.LiveConfigRoot(prep.sandboxID)
	}
	if configRoot == "" {
		agent, err := s.sessionAgent(prep.row)
		if err != nil {
			return "", err
		}
		configRoot = agent.Layout.ConfigRoot
	}
	return configRoot, nil
}

func (s *SoloService) prepareSoloCommand(agentName string, turn *soloTurn, hasReferences bool) error {
	return soloflow.PrepareCommand(turn, hasReferences, func() []string {
		return s.configuredSkillNames(agentName)
	})
}

func (c *soloChat) executeContextCommand(ctx context.Context, turn *soloTurn, started time.Time) error {
	if turn.Command.Name == chatcmd.Compact {
		return c.compact(ctx, turn, started)
	}
	return c.svc.WriteContextChange(ctx, c.id, soloapi.ContextChange{
		TurnID: turn.ID, Text: turn.Text, Pending: turn.Command.Name, NewContext: turn.Command.Name == chatcmd.New,
	}, started)
}

func (s *SoloService) beginWorkspaceChanges(ctx context.Context, prep soloTurnPrep, turnID string) func(bool) {
	if s.sbx == nil || s.sbx.WorkspaceCaptureBinder() == nil {
		return func(bool) {}
	}
	scope := workspacechanges.SoloScope(prep.row.ID, prep.row.Restarts, prep.row.Repos)
	if len(scope.Repos) == 0 {
		return func(bool) {}
	}
	sb, err := s.sbx.AttachResident(ctx, prep.sandboxID)
	if err != nil {
		return func(bool) {}
	}
	scope.Workspace = sb.Name
	before := s.sbx.WorkspaceCaptureBinder().For(sb).Begin(ctx, scope)
	return func(interrupted bool) {
		s.sbx.WorkspaceCaptureBinder().For(sb).Finish(ctx, scope, turnID, before, interrupted)
	}
}

func (s *SoloService) contextPreambleChecked(l lang.Tag, sessionID, exceptMsgID, header, contextID string, compact bool) (string, []models.PromptImage, error) {
	return history.ContextPreamble(s.db, l, sessionID, exceptMsgID, header, contextID, compact, s.renderReferenceIndex)
}
