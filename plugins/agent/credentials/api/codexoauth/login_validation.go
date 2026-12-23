package codexoauth

import (
	"encoding/json"
	"net/http"
	"strings"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
)

var (
	// ErrCodexLoginFileEmpty rejects a blank paste so the slot stays unconfigured.
	ErrCodexLoginFileEmpty = apperr.New(http.StatusBadRequest, agentcodes.CodexLoginFileEmpty, "the Codex login file cannot be empty", nil)
	// ErrCodexLoginFileAPIKey rejects an API key or an API-key-mode login file.
	ErrCodexLoginFileAPIKey = apperr.New(http.StatusBadRequest, agentcodes.CodexLoginFileAPIKey, "Codex platform sign-in takes a ChatGPT login file, not an API key; to use an API key, choose a Responses model connection", nil)
	// ErrCodexLoginFileInvalid rejects text that is not a ChatGPT auth.json.
	ErrCodexLoginFileInvalid = apperr.New(http.StatusBadRequest, agentcodes.CodexLoginFileInvalid, "this is not a valid Codex auth.json", nil)
	// ErrCodexLoginFileNoRefreshToken rejects a login the platform cannot renew.
	ErrCodexLoginFileNoRefreshToken = apperr.New(http.StatusBadRequest, agentcodes.CodexLoginFileNoRefreshToken, "the Codex login file has no refresh_token, so the platform cannot renew it", nil)
)

// codexAuthMode identifies known auth_mode values in a Codex login file.
//
//grasp:enum
type codexAuthMode string

const (
	codexAuthModeAPIKeyCompact     codexAuthMode = "apikey"
	codexAuthModeAPIKeySnake       codexAuthMode = "api_key"
	codexAuthModeAPIKeyHyphen      codexAuthMode = "api-key"
	codexAuthModeChatGPT           codexAuthMode = "chatgpt"
	codexAuthModeChatGPTAuthTokens codexAuthMode = "chatgpt_auth_tokens"
)

// ValidateLoginFile accepts a ChatGPT login file the platform can renew:
// a JSON auth.json with a refresh token. Blank content, a raw API key and an
// API-key-mode file are rejected with their own messages.
func ValidateLoginFile(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ErrCodexLoginFileEmpty
	}
	if strings.HasPrefix(trimmed, "sk-") {
		return ErrCodexLoginFileAPIKey
	}
	if codexAuthModeAPIKey(trimmed) {
		return ErrCodexLoginFileAPIKey
	}
	auth, err := ParseAuthFile(trimmed)
	if err != nil {
		return ErrCodexLoginFileInvalid
	}
	if strings.TrimSpace(auth.RefreshToken()) == "" {
		return ErrCodexLoginFileNoRefreshToken
	}
	return nil
}

func codexAuthModeAPIKey(trimmed string) bool {
	var doc map[string]json.RawMessage
	if json.Unmarshal([]byte(trimmed), &doc) != nil {
		return false
	}
	mode := codexAuthMode(strings.ToLower(strings.TrimSpace(jsonStringField(doc, "auth_mode"))))
	switch mode {
	case codexAuthModeAPIKeyCompact, codexAuthModeAPIKeySnake, codexAuthModeAPIKeyHyphen:
		return true
	} //exhaustive:ignore Only explicit API-key modes bypass inference from the auth document.
	key := strings.TrimSpace(jsonStringField(doc, "OPENAI_API_KEY"))
	if strings.HasPrefix(key, "sk-") && mode != codexAuthModeChatGPT && mode != codexAuthModeChatGPTAuthTokens {
		if _, ok := doc["tokens"]; !ok {
			return true
		}
	}
	return false
}

func jsonStringField(doc map[string]json.RawMessage, key string) string {
	raw, ok := doc[key]
	if !ok {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}
