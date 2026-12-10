package s3store

const (
	BlobNamespace    = "blobs"
	BlobFile         = "blob"
	BlobMetadata     = "meta.json"
	PayloadNamespace = "payloads"
	ArchiveNamespace = "workspace"
	DigestNamespace  = "sha256"
)

func AttachmentPrefix(id string) string {
	return BlobNamespace + "/" + id[:min(len(id), 2)] + "/" + id + "/"
}

func PayloadPrefix(archive string) string {
	prefix := PayloadNamespace + "/"
	if archive != "" {
		prefix += ArchiveNamespace + "/" + archive + "/"
	}
	return prefix
}

func PayloadKey(archive, digest string) string {
	return PayloadPrefix(archive) + DigestNamespace + "/" + digest[:2] + "/" + digest
}
