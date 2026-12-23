package attachments

import "github.com/cocofhu/grasp/plugins/storage/filestore"

// ArtifactKind describes the content of an Artifact, ArtifactVersion or ArtifactAttachment.
//
//grasp:enum
type ArtifactKind string

const (
	ArtifactKindUnset    ArtifactKind = ""
	ArtifactKindText     ArtifactKind = "text"
	ArtifactKindMarkdown ArtifactKind = "markdown"
	ArtifactKindJSON     ArtifactKind = "json"
	ArtifactKindYAML     ArtifactKind = "yaml"
	ArtifactKindHTML     ArtifactKind = "html"
	ArtifactKindImage    ArtifactKind = filestore.ArtifactImageKind
	ArtifactKindPDF      ArtifactKind = "pdf"
	ArtifactKindAudio    ArtifactKind = "audio"
	ArtifactKindVideo    ArtifactKind = "video"
	ArtifactKindFile     ArtifactKind = "file"
)
