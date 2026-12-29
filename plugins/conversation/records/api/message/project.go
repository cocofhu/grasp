package message

import (
	"context"
	"strings"
)

// ProjectIDPrefix is a server-issued namespace for shared sessions. Ordinary
// conversation IDs contain a UUID directly after IDPrefix. A membership change
// must never convert those conversations into project history.
const ProjectIDPrefix = IDPrefix + "team-"

// IsProjectChat classifies the persisted identifier, not an access grant.
// Authorization always includes the active project, account and current role.
func IsProjectChat(id string) bool { return strings.HasPrefix(id, ProjectIDPrefix) }

type projectOnlyKey struct{}

// ProjectChatsOnly narrows an already owner-scoped query to shared sessions.
func ProjectChatsOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, projectOnlyKey{}, true)
}

func OnlyProjectChats(ctx context.Context) bool {
	return ctx.Value(projectOnlyKey{}) == true
}
