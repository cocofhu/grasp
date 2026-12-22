package gateway

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"

	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
)

func untarRuntime(t *testing.T, data []byte) map[string]string {
	t.Helper()
	gr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gr)
	out := map[string]string{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(tr)
		out[hdr.Name] = string(b)
	}
}

func fingerprintSpec(t *testing.T) Spec {
	t.Helper()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "rules", "r.md"), []byte("rule"), 0o644); err != nil {
		t.Fatal(err)
	}
	return Spec{
		Env: map[string]string{
			"AGENT_PROVIDER": "claude_code", "MULTI": "a\nb 'c'",
			"SANDBOX_INJECT": "x", "SSH_KEY": "k", "bad-name": "v",
		},
		ConfigHome: home,
		ConfigRoot: "/root/.claude",
	}
}

func TestPersistedGitBindingFingerprintSurvivesLanguageSupport(t *testing.T) {
	spec := Spec{GitCredentials: []hostingapi.GitCredential{{ID: "repo", Kind: hostingapi.CredentialSSH}}}
	// This digest was stored by the version before languages was added to sandbox environments.
	if got := SpecFingerprint(spec); got != "64c1a9edccd01960b30b10548e18e29cf3777e83685ed27b96d78d277eeb41d5" {
		t.Fatalf("existing Conversation Git binding would be marked stale: %s", got)
	}
}

func TestSpecFingerprint(t *testing.T) {
	spec := fingerprintSpec(t)
	a := SpecFingerprint(spec)
	if a == "" || a != SpecFingerprint(spec) {
		t.Fatal("fingerprint not stable")
	}
	// Plumbing keys do not count.
	spec.Env["SANDBOX_INJECT"] = "other"
	if SpecFingerprint(spec) != a {
		t.Fatal("plumbing env changed the fingerprint")
	}
	spec.Env["GRASP_AGENT_NAME"] = "n2"
	if SpecFingerprint(spec) == a {
		t.Fatal("env change not fingerprinted")
	}
	b := SpecFingerprint(spec)
	if err := os.WriteFile(filepath.Join(spec.ConfigHome, "rules", "r.md"), []byte("rule2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if SpecFingerprint(spec) == b {
		t.Fatal("config home change not fingerprinted")
	}
	spec.ConfigHome = filepath.Join(t.TempDir(), "missing")
	if SpecFingerprint(spec) != "" {
		t.Fatal("unreadable config home fingerprinted")
	}
}
