package storage

import (
	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	sessionavatar "github.com/cocofhu/grasp/plugins/conversation/records/api/avatar"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/usageinput"
)

// PresentSession selects the saved fields that can be returned to the client.
func PresentSession(row *api.Session) api.SessionRecord {
	return api.SessionRecord{
		WorkspaceDeleted: row.WorkspaceDeleted, WorkDir: row.WorkDir, ProjectID: row.ProjectID, SpaceID: row.SpaceID, TaskID: row.TaskID, WorkspaceKind: row.WorkspaceKind, SourceSessionID: row.SourceSessionID,
		ID: row.ID, UserID: row.UserID, Title: row.Title, AgentName: row.AgentName,
		Avatar:         sessionavatar.Icon{Shape: row.AvatarShape, Color: row.AvatarColor},
		InitialModelID: row.InitialModelID, InitialConfigurationID: row.InitialConfigurationID,
		CurrentModelID: row.CurrentModelID, CurrentConfigurationID: row.CurrentConfigurationID,
		ReasoningEffort: row.CurrentReasoningEffort, ServiceTier: row.CurrentServiceTier, ModelNotice: row.ModelNotice,
		Repos: row.Repos, SandboxID: row.SandboxID, Status: string(row.Status), Error: row.Error, Restarts: row.Restarts,
		LastActiveAt: row.LastActiveAt, ClosedAt: row.ClosedAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

// PresentMessages selects the transcript's wire fields, including existing nil
// and empty slice representations.
func PresentMessages(rows []conversationschema.ConversationMessage) []api.Message {
	if rows == nil {
		return nil
	}
	out := make([]api.Message, len(rows))
	for i, row := range rows {
		usage, byModel := usageinput.Measurements(row.Usage, row.UsageByModel)
		out[i] = api.Message{
			TurnID: row.TurnID, ID: row.ID, SessionID: row.SessionID,
			Role: string(row.Role), Content: row.Content, Events: row.Events,
			Files:       projectSlice(row.Files, attachment),
			Images:      projectSlice(row.Images, func(image models.PromptImage) api.Image { return api.Image(image) }),
			Annotations: projectSlice(row.Annotations, func(mark models.ReactAnnotation) api.Annotation { return api.Annotation(mark) }),
			References:  projectSlice(row.References, pinnedReference),
			Questions:   projectSlice(row.Questions, savedQuestion), Forms: projectSlice(row.Forms, savedForm),
			Status: string(row.Status), Error: row.Error, Usage: usage, UsageByModel: byModel,
			Execution: (*api.Execution)(row.Execution), DurationMs: row.DurationMs, CreatedAt: row.CreatedAt,
		}
	}
	return out
}

// projectSlice preserves nil as well as a non-nil empty collection.
func projectSlice[T, U any](items []T, project func(T) U) []U {
	if items == nil {
		return nil
	}
	out := make([]U, len(items))
	for i, item := range items {
		out[i] = project(item)
	}
	return out
}

func attachment(file models.ArtifactAttachment) artifactapi.Attachment {
	return artifactapi.Attachment{
		ArtifactID: file.ArtifactID, Revision: file.Revision, Name: file.Name,
		Kind: string(file.Kind), MimeType: file.MimeType, SizeBytes: file.SizeBytes, Caption: file.Caption,
	}
}

func pinnedReference(ref models.MessageReference) api.Reference {
	return api.Reference{
		ID: ref.ID, Kind: string(ref.Kind), Target: ref.Target, Title: ref.Title, URL: ref.URL,
		Anchor: ref.Anchor, Messages: ref.Messages, State: string(ref.State), Access: string(ref.Access),
		Error: ref.Error, CreatedAt: ref.CreatedAt,
	}
}

func savedQuestion(question models.ReactQuestion) api.Question {
	return api.Question{
		ID: question.ID, Prompt: question.Prompt, AllowMultiple: question.AllowMultiple,
		Options: projectSlice(question.Options, func(option models.ReactOption) api.Option { return api.Option(option) }),
	}
}

func savedForm(form models.ReactForm) api.Form {
	return api.Form{Title: form.Title, Fields: projectSlice(form.Fields, func(field models.ReactFormField) api.FormField {
		return api.FormField{
			Name: field.Name, Label: field.Label, Type: string(field.Type),
			Placeholder: field.Placeholder, Value: field.Value, Required: field.Required, Why: field.Why,
		}
	})}
}

// MessageAttachment converts a delivered file to a persisted chat attachment.
func MessageAttachment(file artifactapi.Attachment) models.ArtifactAttachment {
	return models.ArtifactAttachment{
		ArtifactID: file.ArtifactID, Revision: file.Revision, Name: file.Name, Kind: models.ArtifactKind(file.Kind),
		MimeType: file.MimeType, SizeBytes: file.SizeBytes, Caption: file.Caption,
	}
}
