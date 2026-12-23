package credentialtest

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/codexoauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
)

func SetKey(t *testing.T) {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	t.Setenv(crypto.SecretsKeyEnv, base64.StdEncoding.EncodeToString(b))
}

func CodexJWT(claims map[string]any) string {
	enc := base64.RawURLEncoding
	head := enc.EncodeToString([]byte(`{"alg":"none"}`))
	body, _ := json.Marshal(claims)
	return head + "." + enc.EncodeToString(body) + ".sig"
}

func CodexAccess(n int, exp time.Time) string {
	return CodexJWT(map[string]any{"exp": exp.Unix(), "n": n})
}

func CodexIDToken() string {
	return CodexJWT(map[string]any{"email": "dev@example.com", "https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "acct-1"}})
}

func CodexLogin(t *testing.T, access, refresh string) string {
	t.Helper()
	body, err := codexoauth.NewAuthFile(codexoauth.Tokens{IDToken: CodexIDToken(), AccessToken: access, RefreshToken: refresh}, time.Now()).Encode()
	if err != nil {
		t.Fatal(err)
	}
	return body
}
