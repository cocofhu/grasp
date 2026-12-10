package codexoauth

import (
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

const (
	// LegacyGatewayRepaste is the text older sandbox runtimes write for a
	// refused login. Recognized only; users see ErrCodexLoginRejected in their
	// language, which current runtimes write verbatim.
	LegacyGatewayRepaste = "Codex 登录已失效或无法刷新，请在工作区凭据中用设备码重新登录 ChatGPT，或请重新粘贴登录文件（~/.codex/auth.json）"
	// LegacyRepasteMark is the phrase older failure records and gateways share.
	LegacyRepasteMark = "请重新粘贴登录文件"
)

// ErrLoginRejected is the catalog error used for authentication failures
// that require the workspace user to sign in again.
var ErrLoginRejected = prompts.NewError(prompts.RuntimeCodexLoginRejected, nil)

// IsRepasteText reports the platform's own refused-login text, in any
// language, as written now or by older servers and gateways.
func IsRepasteText(text string) bool {
	if strings.Contains(text, LegacyGatewayRepaste) || strings.Contains(text, LegacyRepasteMark) {
		return true
	}
	for _, l := range lang.Supported {
		if strings.Contains(text, prompts.Message(l, ErrLoginRejected)) {
			return true
		}
	}
	return false
}

// IsAuthRejectionText reports a CLI login-failure body: the login was
// refused or could not be refreshed. It does not match incidental phrases such
// as "refresh token" or "codex login" in a successful turn.
func IsAuthRejectionText(text string) bool {
	s := strings.ToLower(text)
	if s == "" {
		return false
	}
	if IsRepasteText(text) {
		return true
	}
	phrases := []string{
		"not logged in",
		"please log in",
		"please login",
		"failed to refresh",
		"could not refresh",
		"couldn't refresh",
		"unable to refresh",
		"invalid_grant",
		"re-authenticate",
		"reauthenticate",
		"authentication required",
		"authentication failed",
		"login required",
		"missing bearer",
		// Rotation failures reported by codex-cli 0.164 when the refresh
		// token was used elsewhere, expired, revoked, or (in a platform
		// sandbox copy) is empty.
		"refresh_token_reused",
		"refresh_token_expired",
		"refresh_token_invalidated",
		"could not be refreshed",
		"sign in again",
		"log in again",
		"token data is not available",
		// Other codex-cli 0.164 auth-recovery messages. A sandbox copy (empty
		// refresh token) that hits a 401 ends with "Failed to refresh token:
		// 400 Bad Request", matched above.
		"chatgpt auth is missing",
		"no more recovery steps available",
	}
	for _, p := range phrases {
		if strings.Contains(s, p) {
			return true
		}
	}
	// codex-cli 0.160.1 reports a missing or rejected ChatGPT login as
	// "401 Unauthorized" against api.openai.com, not "please log in"; 0.164
	// with a null refresh token reports it against chatgpt.com/backend-api.
	if strings.Contains(s, "401 unauthorized") &&
		(strings.Contains(s, "api.openai.com") || strings.Contains(s, "chatgpt.com/backend-api")) {
		return true
	}
	return false
}
