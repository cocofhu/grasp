package filestore

// serializerName identifies the file payload serializers registered with GORM.
//
//grasp:enum
type serializerName string

const (
	serializerText  serializerName = "filetext"
	serializerJSON  serializerName = "filejson"
	serializerBytes serializerName = "filebytes"
)

// artifactPayloadTable identifies the artifact tables with dedicated image payload storage.
//
//grasp:enum
type artifactPayloadTable string

const (
	tableArtifacts        artifactPayloadTable = "artifacts"
	tableArtifactVersions artifactPayloadTable = "artifact_versions"
)
