package httpapi

// DoctorArtifactSessionCreated contains the short-lived credentials returned by the local diagnostic endpoint.
type DoctorArtifactSessionCreated struct {
	ID           string `json:"id"`
	RunA         string `json:"run_a"`
	TokenA       string `json:"token_a"`
	RunB         string `json:"run_b"`
	TokenB       string `json:"token_b"`
	CleanupToken string `json:"cleanup_token"`
}
