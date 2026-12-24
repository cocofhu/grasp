package sandboxstate

// EnvEntry is one session-scoped sandbox OS environment variable (key/value + secret flag).
// Secret only affects API/UI read masking; the DB stores plaintext for runtime injection.
type EnvEntry struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Secret bool   `json:"secret,omitempty"`
}
