package textutil

import "regexp"

// RedactPresignedCredentials strips S3 signing parameters from text that may
// be persisted or logged. It handles the escaped ampersands in JSON frames
// as well as plain URLs.
func RedactPresignedCredentials(data []byte) []byte {
	if !signedCredential.Match(data) {
		return data
	}
	return signedCredential.ReplaceAll(data, []byte("s3-credential-redacted"))
}

var signedCredential = regexp.MustCompile(`(?i)X-Amz-(?:Signature|Credential|Security-Token)(?:=|%3D)[A-Za-z0-9_%./+~=-]+`)
