// Package messages owns the reference plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/kernel/i18n"
)

//go:embed locales
var files embed.FS

var catalog = i18n.MustLoad(files)

var (
	ReferenceArtifactDeleted          = catalog.Key("reference.artifact_deleted")
	ReferenceArtifactEntry            = catalog.Key("reference.artifact_entry")
	ReferenceArtifactInvalid          = catalog.Key("reference.artifact_invalid")
	ReferenceArtifactMissing          = catalog.Key("reference.artifact_missing")
	ReferenceArtifactUnavailable      = catalog.Key("reference.artifact_unavailable")
	ReferenceArtifactUnreadable       = catalog.Key("reference.artifact_unreadable")
	ReferenceGitHubDenied             = catalog.Key("reference.github_denied")
	ReferenceGitHubDiscussionHint     = catalog.Key("reference.github_discussion_hint")
	ReferenceGitHubEntry              = catalog.Key("reference.github_entry")
	ReferenceGitHubHint               = catalog.Key("reference.github_hint")
	ReferenceGitHubIssueCommands      = catalog.Key("reference.github_issue_commands")
	ReferenceGitHubPRCommands         = catalog.Key("reference.github_pr_commands")
	ReferenceGitHubReasonForbidden    = catalog.Key("reference.github_reason_forbidden")
	ReferenceGitHubReasonNotFound     = catalog.Key("reference.github_reason_not_found")
	ReferenceGitHubReasonUnauthorized = catalog.Key("reference.github_reason_unauthorized")
	ReferenceGitHubTryPublic          = catalog.Key("reference.github_try_public")
	ReferenceIndexGitHub              = catalog.Key("reference.index_github")
	ReferenceIndexSession             = catalog.Key("reference.index_session")
	ReferenceSessionDeleted           = catalog.Key("reference.session_deleted")
	ReferenceSessionEmpty             = catalog.Key("reference.session_empty")
	ReferenceSessionEntry             = catalog.Key("reference.session_entry")
	ReferenceSessionFull              = catalog.Key("reference.session_full")
	ReferenceSessionSnapshot          = catalog.Key("reference.session_snapshot")
	ReferenceSessionTruncated         = catalog.Key("reference.session_truncated")
	ReferenceSessionUnavailable       = catalog.Key("reference.session_unavailable")
	ToolReferenceUnavailable          = catalog.Key("tools.reference_unavailable")
	ToolReadReferenceCursor           = catalog.Key("tools.read_reference_cursor")
	ToolReadReferenceDescription      = catalog.Key("tools.read_reference_description")
	ToolReadReferenceRef              = catalog.Key("tools.read_reference_ref")
)
