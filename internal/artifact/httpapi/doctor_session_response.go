package httpapi

// DoctorArtifactSessionCreated contains the short-lived credentials returned by the local diagnostic endpoint.
type DoctorArtifactSessionCreated struct {
	ID           string `json:"id"`
	SessionA     string `json:"session_a"`
	TokenA       string `json:"token_a"`
	SessionB     string `json:"session_b"`
	TokenB       string `json:"token_b"`
	CleanupToken string `json:"cleanup_token"`
}
