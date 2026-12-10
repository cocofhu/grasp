package blob

// storageDriver identifies the blob driver names recognized by NewFromConfig.
//
//grasp:enum
type storageDriver string

const (
	storageDriverUnset storageDriver = ""
	storageDriverLocal storageDriver = "local"
	storageDriverCOS   storageDriver = "cos"
	storageDriverS3    storageDriver = "s3"
)
