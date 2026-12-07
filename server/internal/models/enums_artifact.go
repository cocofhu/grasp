package models

import "github.com/cocofhu/grasp/internal/filestore/local"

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

// ArtifactMetaKind records the legacy format label on an AcpEvent artifact annotation.
//
//grasp:enum
type ArtifactMetaKind string

const (
	ArtifactMetaKindMarkdown ArtifactMetaKind = "md"
)
