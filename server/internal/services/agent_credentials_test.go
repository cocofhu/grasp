package services

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/textutil"
	"gorm.io/gorm"
)

// homeRunner runs placement scripts with bash in a temporary HOME, so tests
// check what actually lands on disk.
type homeRunner struct {
	home    string
	scripts []string
	fail    error
}

func (r *homeRunner) ExecScript(ctx context.Context, _ string, _ time.Duration, interpreter, script string) (string, error) {
	r.scripts = append(r.scripts, script)
	if r.fail != nil {
		return "", r.fail
	}
	cmd := exec.CommandContext(ctx, interpreter, "-s")
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = []string{"HOME=" + r.home, "PATH=" + os.Getenv("PATH")}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

type agentCredFixture struct {
	db     *gorm.DB
	creds  *CredentialService
	broker *AgentCredentialBroker
	runner *homeRunner
	ws     string
}

func newAgentCredFixture(t *testing.T) agentCredFixture {
	t.Helper()
	setCredentialKey(t)
	db := newTestDB(t)
	home := t.TempDir()
	ws := filepath.Join(home, "workspace")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	runner := &homeRunner{home: home}
	creds := NewCredentialService(db)
	preview := NewPreviewService(db, nil)
	broker := NewAgentCredentialBroker(db, preview.PreviewSandbox, runner, NewAuditService(db), ws)
	creds.SetAgentReclaimer(broker.Reclaim)
	t.Cleanup(func() {
		var rows []models.Credential
		db.Find(&rows)
		for _, r := range rows {
			textutil.AgentSecretLiterals.Drop(r.ID)
		}
	})
	return agentCredFixture{db: db, creds: creds, broker: broker, runner: runner, ws: ws}
}

// soloScope creates a running Solo session of user with its sandbox and
// returns the MCP run ID.
func (f agentCredFixture) soloScope(t *testing.T, user string) string {
	t.Helper()
	runID := models.SoloArtifactRunPrefix + "s-" + user + "-x"
	sb := models.Sandbox{Name: "sbx-" + user, Profile: "agent", Purpose: SandboxPurposeSolo, Status: "running", RunID: runID, NodeID: "solo", ThreadID: "s-" + user}
	if err := f.db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&models.SoloSession{ID: "s-" + user, UserID: user, AgentName: "agent", Status: models.SoloStatusRunning, SandboxID: sb.ID}).Error; err != nil {
		t.Fatal(err)
	}
	return runID
}

func (f agentCredFixture) runScope(t *testing.T, runID, node string) {
	t.Helper()
	if err := f.db.Create(&models.Sandbox{Name: "sbx-" + runID, Profile: "agent", Purpose: "run", Status: "running", RunID: runID, NodeID: node}).Error; err != nil {
		t.Fatal(err)
	}
}

func (f agentCredFixture) create(t *testing.T, in CredentialInput) CredentialView {
	t.Helper()
	in.Purpose = models.CredentialPurposeAgent
	v, err := f.creds.Create(in)
	if err != nil {
		t.Fatalf("create %s: %v", in.Name, err)
	}
	return v
}

func (f agentCredFixture) read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.runner.home, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

func (f agentCredFixture) missing(t *testing.T, rel string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(f.runner.home, rel)); !os.IsNotExist(err) {
		t.Fatalf("%s still exists (err=%v)", rel, err)
	}
}

func loginInput(name string) CredentialInput {
	return CredentialInput{SecretKind: models.AgentCredentialLogin, Name: name,
		Fields:  map[string]string{"url": "https://admin.example.com/login", "username": "agent-bot"},
		Secrets: map[string]string{"password": "s3cret-Passw0rd!"}}
}

func testPrivateKey(t *testing.T, passphrase string) string {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen unavailable")
	}
	path := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", passphrase, "-f", path, "-C", "test").CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v %s", err, out)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAgentCredentialValidation(t *testing.T) {
	f := newAgentCredFixture(t)
	bad := []CredentialInput{
		{SecretKind: "cookie", Name: "x"},
		{SecretKind: models.AgentCredentialLogin, Name: "x", Fields: map[string]string{"url": "ftp://h", "username": "u"}, Secrets: map[string]string{"password": "p"}},
		{SecretKind: models.AgentCredentialLogin, Name: "x", Fields: map[string]string{"url": "https://h", "username": "u"}},
		{SecretKind: models.AgentCredentialLogin, Name: "x", Fields: map[string]string{"url": "https://h", "username": "u", "extra": "1"}, Secrets: map[string]string{"password": "p"}},
		{SecretKind: models.AgentCredentialLogin, Name: "x", Fields: map[string]string{"url": "https://h", "username": "u"}, Secrets: map[string]string{"password": "p", "totpSecret": "not base32!"}},
		{SecretKind: models.AgentCredentialAPIKey, Name: "x", Fields: map[string]string{"envKey": "1BAD"}, Secrets: map[string]string{"value": "v"}},
		{SecretKind: models.AgentCredentialAPIKey, Name: "x", Fields: map[string]string{"envKey": "OK", "hosts": "bad host!"}, Secrets: map[string]string{"value": "v"}},
		{SecretKind: models.AgentCredentialAPIKey, Name: "x", Fields: map[string]string{"envKey": "OK"}, Secrets: map[string]string{"value": "two\nlines"}},
		{SecretKind: models.AgentCredentialFile, Name: "x", Fields: map[string]string{"path": "/etc/passwd"}, Secrets: map[string]string{"content": "c"}},
		{SecretKind: models.AgentCredentialFile, Name: "x", Fields: map[string]string{"path": "~/../x"}, Secrets: map[string]string{"content": "c"}},
		{SecretKind: models.AgentCredentialFile, Name: "x", Fields: map[string]string{"path": "~/workspace/.env"}, Secrets: map[string]string{"content": "c"}},
		{SecretKind: models.AgentCredentialFile, Name: "x", Fields: map[string]string{"path": "~/.ssh/config"}, Secrets: map[string]string{"content": "c"}},
		{SecretKind: models.AgentCredentialFile, Name: "x", Fields: map[string]string{"path": "~/a b"}, Secrets: map[string]string{"content": "c"}},
		{SecretKind: models.AgentCredentialSSH, Name: "x", Fields: map[string]string{"host": "h", "user": "root"}, Secrets: map[string]string{"privateKey": "not a key"}},
		{SecretKind: models.AgentCredentialLogin, Name: "x", Scope: "team", Fields: map[string]string{"url": "https://h", "username": "u"}, Secrets: map[string]string{"password": "p"}},
		{SecretKind: models.AgentCredentialLogin, Name: "x", Scope: AgentCredentialScopePersonal, Fields: map[string]string{"url": "https://h", "username": "u"}, Secrets: map[string]string{"password": "p"}},
		{SecretKind: models.AgentCredentialLogin, Name: "", Fields: map[string]string{"url": "https://h", "username": "u"}, Secrets: map[string]string{"password": "p"}},
	}
	for i, in := range bad {
		in.Purpose = models.CredentialPurposeAgent
		if _, err := f.creds.Create(in); err == nil {
			t.Fatalf("case %d accepted: %+v", i, in)
		}
	}
	for _, tc := range []struct{ field, value string }{{"port", "70000"}, {"host", "invalid host"}} {
		fields := map[string]string{"host": "example.test", "user": "root"}
		fields[tc.field] = tc.value
		_, err := f.creds.Create(CredentialInput{Purpose: "agent", SecretKind: models.AgentCredentialSSH, Name: "x", Fields: fields})
		var invalid *AgentCredentialFieldError
		if !errors.As(err, &invalid) || invalid.Field != tc.field {
			t.Fatalf("invalid SSH %s: got %v", tc.field, err)
		}
	}
	var fe *AgentCredentialFieldError
	_, err := f.creds.Create(CredentialInput{Purpose: "agent", SecretKind: models.AgentCredentialFile, Name: "x", Fields: map[string]string{"path": "~/.grasp/x"}, Secrets: map[string]string{"content": "c"}})
	if !errors.As(err, &fe) || fe.Field != "path" || !errors.Is(err, ErrAgentCredentialInput) {
		t.Fatalf("field error = %v", err)
	}

	in := loginInput("Admin")
	in.Secrets["totpSecret"] = "otpauth://totp/x?secret=gezd gnbv gy3t qojq&issuer=x"
	note := "只用于 staging"
	in.Note = &note
	v := f.create(t, in)
	if v.Scope != AgentCredentialScopeWorkspace || v.Note != "只用于 staging" || v.Type != "agent" || v.EnvKey != "" {
		t.Fatalf("view = %+v", v)
	}
	raw, _ := json.Marshal(v)
	if strings.Contains(string(raw), "s3cret") || strings.Contains(string(raw), "GEZD") {
		t.Fatalf("view leaks a secret: %s", raw)
	}
	if fields, _ := v.Metadata[agentSecretFieldsKey].([]string); strings.Join(fields, ",") != "password,totpSecret" {
		t.Fatalf("secret fields = %v", v.Metadata)
	}
	if _, err := f.creds.Create(CredentialInput{Purpose: "agent", SecretKind: models.AgentCredentialAPIKey, Name: "admin",
		Fields: map[string]string{"envKey": "K"}, Secrets: map[string]string{"value": "v"}}); !errors.Is(err, ErrCredentialAliasTaken) {
		t.Fatalf("duplicate alias err = %v", err)
	}
	const apiValue = "sample-credential-value"
	api := f.create(t, CredentialInput{SecretKind: models.AgentCredentialAPIKey, Name: "Sample API",
		Fields: map[string]string{"envKey": "SAMPLE_KEY", "hosts": "api.example.test, files.example.test"}, Secrets: map[string]string{"value": apiValue}})
	if api.Metadata["hosts"] != "api.example.test, files.example.test" {
		t.Fatalf("hosts = %v", api.Metadata["hosts"])
	}
	if key, value, ok := f.creds.ResolveSelectedValue(api.ID); ok || key != "" || value != "" {
		t.Fatal("agent credential resolved as a tool credential")
	}
	if _, ok := f.creds.ResolveReferences()["credential:"+api.ID]; ok {
		t.Fatal("agent credential exposed to MCP templates")
	}
	if got := textutil.AgentSecretLiterals.Redact("key=" + apiValue + " pw=s3cret-Passw0rd!"); got != "key=[REDACTED:Sample API] pw=[REDACTED:Admin]" {
		t.Fatalf("secrets not masked: %s", got)
	}
}

func TestAgentCredentialPersonalScope(t *testing.T) {
	f := newAgentCredFixture(t)
	shared := f.create(t, loginInput("Shared"))
	in := loginInput("Mine")
	in.Scope, in.Owner = AgentCredentialScopePersonal, "alice"
	mine := f.create(t, in)
	in = loginInput("Mine")
	in.Scope, in.Owner = AgentCredentialScopePersonal, "bob"
	bobs := f.create(t, in)
	if mine.Scope != AgentCredentialScopePersonal {
		t.Fatalf("scope = %q", mine.Scope)
	}
	ids := func(viewer string) string {
		rows, err := f.creds.List(viewer)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range rows {
			out = append(out, r.Name)
		}
		return strings.Join(out, ",")
	}
	if got := ids("alice"); !strings.Contains(got, "Mine") || !strings.Contains(got, "Shared") || strings.Count(got, "Mine") != 1 {
		t.Fatalf("alice sees %s", got)
	}
	if _, err := f.creds.GetFor(bobs.ID, "alice"); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatalf("alice read bob's credential: %v", err)
	}
	if _, err := f.creds.Update(bobs.ID, CredentialInput{Owner: "alice", Name: "stolen"}); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatalf("alice renamed bob's credential: %v", err)
	}
	if _, err := f.creds.Update(mine.ID, CredentialInput{Owner: "alice", Scope: AgentCredentialScopeWorkspace}); err == nil {
		t.Fatal("scope changed after create")
	}
	if _, err := f.creds.Update(shared.ID, CredentialInput{Owner: "bob", Name: "Shared 2"}); err != nil {
		t.Fatalf("shared rename: %v", err)
	}
	if _, err := f.creds.GetFor(shared.ID, ""); err != nil {
		t.Fatalf("shared hidden: %v", err)
	}
	// A personal row of another purpose is never current.
	f.db.Model(&models.Credential{}).Where("id = ?", shared.ID).Update("purpose", "mcp")
	f.db.Model(&models.Credential{}).Where("id = ?", shared.ID).Update("owner_user_id", "alice")
	if _, err := f.creds.GetFor(shared.ID, "alice"); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatal("owned non-agent credential accepted")
	}
}

func TestAgentCredentialUpdateSecrets(t *testing.T) {
	f := newAgentCredFixture(t)
	in := loginInput("Admin")
	in.Secrets["totpSecret"] = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	v := f.create(t, in)
	var reclaimed []string
	f.creds.SetAgentReclaimer(func(id string) { reclaimed = append(reclaimed, id) })

	note := "new note"
	v2, err := f.creds.Update(v.ID, CredentialInput{Note: &note, Secrets: map[string]string{"password": ""}})
	if err != nil || v2.SecretRevision != v.SecretRevision || v2.Note != note || len(reclaimed) != 0 {
		t.Fatalf("note update: %+v %v reclaimed=%v", v2, err, reclaimed)
	}
	v3, err := f.creds.Update(v.ID, CredentialInput{ClearSecrets: []string{"totpSecret"}})
	if err != nil || v3.SecretRevision != v.SecretRevision+1 || len(reclaimed) != 1 {
		t.Fatalf("clear totp: %+v %v reclaimed=%v", v3, err, reclaimed)
	}
	if fields, _ := v3.Metadata[agentSecretFieldsKey].([]string); strings.Join(fields, ",") != "password" {
		t.Fatalf("secret fields = %v", v3.Metadata)
	}
	if _, err := f.creds.Update(v.ID, CredentialInput{ClearSecrets: []string{"password"}}); err == nil {
		t.Fatal("cleared a required secret")
	}
	v4, err := f.creds.Update(v.ID, CredentialInput{Fields: map[string]string{"url": "https://admin.example.com/login", "username": "other"}})
	if err != nil || v4.SecretRevision != v3.SecretRevision+1 || v4.Metadata["username"] != "other" || len(reclaimed) != 2 {
		t.Fatalf("field update: %+v %v", v4, err)
	}
	row := models.Credential{}
	f.db.First(&row, "id = ?", v.ID)
	secrets, _ := decryptAgentSecrets(row)
	if secrets["password"] != "s3cret-Passw0rd!" || secrets["totpSecret"] != "" {
		t.Fatalf("secrets = %v", secrets)
	}
	off := false
	if _, err := f.creds.Update(v.ID, CredentialInput{Enabled: &off}); err != nil || len(reclaimed) != 3 {
		t.Fatalf("disable: %v reclaimed=%v", err, reclaimed)
	}
	if _, err := f.creds.Update(v.ID, CredentialInput{SecretKind: models.AgentCredentialFile}); !errors.Is(err, ErrCredentialPurpose) {
		t.Fatalf("kind change err = %v", err)
	}
	if err := f.creds.Clear(v.ID); err != nil {
		t.Fatal(err)
	}
	cleared, err := f.creds.GetFor(v.ID, "")
	if err != nil || cleared.Configured || cleared.Metadata["username"] != "other" {
		t.Fatalf("cleared = %+v %v", cleared, err)
	}
	if err := f.creds.Remove(v.ID); err != nil || len(reclaimed) != 5 {
		t.Fatalf("remove: %v reclaimed=%v", err, reclaimed)
	}
	if got := textutil.AgentSecretLiterals.Redact("s3cret-Passw0rd!"); got != "s3cret-Passw0rd!" {
		t.Fatalf("removed credential still masked: %s", got)
	}
}

func TestAgentCredentialBrokerScopes(t *testing.T) {
	f := newAgentCredFixture(t)
	shared := f.create(t, loginInput("Shared"))
	in := loginInput("Alice only")
	in.Scope, in.Owner = AgentCredentialScopePersonal, "alice"
	personal := f.create(t, in)
	off := false
	disabled := loginInput("Disabled")
	disabled.Enabled = &off
	f.create(t, disabled)

	alice := f.soloScope(t, "alice")
	bob := f.soloScope(t, "bob")
	f.runScope(t, "run-1", "impl")
	names := func(runID, node string) string {
		items, err := f.broker.ListAgentCredentials(runID, node, lang.ZH)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, it := range items {
			if strings.Contains(it.Note+it.Name, "s3cret") {
				t.Fatal("list leaks a secret")
			}
			out = append(out, it.Name)
		}
		return strings.Join(out, ",")
	}
	if got := names(alice, "solo"); got != "Alice only,Shared" {
		t.Fatalf("alice sees %q", got)
	}
	if got := names(bob, "solo"); got != "Shared" {
		t.Fatalf("bob sees %q", got)
	}
	if got := names("run-1", "impl"); got != "Shared" {
		t.Fatalf("workflow sees %q", got)
	}
	if _, err := f.broker.ListAgentCredentials("run-missing", "impl", lang.ZH); err == nil {
		t.Fatal("listed without a sandbox")
	}
	if _, err := f.broker.UseAgentCredential(context.Background(), bob, "solo", personal.ID, lang.ZH); !errors.Is(err, mcp.ErrCredentialUnavailable) {
		t.Fatalf("bob used alice's credential: %v", err)
	}
	if _, err := f.broker.UseAgentCredential(context.Background(), "run-1", "impl", personal.ID, lang.ZH); !errors.Is(err, mcp.ErrCredentialUnavailable) {
		t.Fatalf("workflow used a personal credential: %v", err)
	}
	if _, err := f.broker.UseAgentCredential(context.Background(), alice, "solo", "cred-../../x", lang.ZH); !errors.Is(err, mcp.ErrCredentialUnavailable) {
		t.Fatalf("bad id: %v", err)
	}
	use, err := f.broker.UseAgentCredential(context.Background(), alice, "solo", shared.ID, lang.ZH)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(use)
	if strings.Contains(string(raw), "s3cret") {
		t.Fatalf("use result leaks the password: %s", raw)
	}
	for _, s := range f.runner.scripts {
		if strings.Contains(s, "s3cret") {
			t.Fatal("plaintext secret on the script")
		}
	}
	var doc map[string]string
	if err := json.Unmarshal([]byte(f.read(t, ".grasp/credentials/"+credentialSlug(shared.ID)+".json")), &doc); err != nil || doc["password"] != "s3cret-Passw0rd!" || doc["username"] != "agent-bot" {
		t.Fatalf("login file = %v %v", doc, err)
	}
	if info, err := os.Stat(filepath.Join(f.runner.home, ".grasp/credentials/"+credentialSlug(shared.ID)+".json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("login file mode = %v %v", info.Mode(), err)
	}
	items, _ := f.broker.ListAgentCredentials(alice, "solo", lang.ZH)
	for _, it := range items {
		if (it.ID == shared.ID) != (it.InSandbox != nil) {
			t.Fatalf("inSandbox = %+v", it)
		}
	}
	uses, err := f.creds.AgentCredentialUses(shared.ID, "bob", 10, true)
	if err != nil || len(uses) != 1 || uses[0].Actor != "alice" || uses[0].RunID != alice || uses[0].Tool != mcp.CredentialToolUse {
		t.Fatalf("uses = %+v %v", uses, err)
	}
	if own, err := f.creds.AgentCredentialUses(shared.ID, "bob", 10, false); err != nil || len(own) != 0 {
		t.Fatalf("bob without audit access sees %+v %v", own, err)
	}
	if own, err := f.creds.AgentCredentialUses(shared.ID, "alice", 10, false); err != nil || len(own) != 1 {
		t.Fatalf("alice's own uses = %+v %v", own, err)
	}
	if _, err := f.creds.AgentCredentialUses(personal.ID, "bob", 10, true); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatalf("bob read alice's usage: %v", err)
	}
	f.runner.fail = errors.New("ssh down")
	if _, err := f.broker.UseAgentCredential(context.Background(), alice, "solo", shared.ID, lang.ZH); err == nil || strings.Contains(err.Error(), "ssh down") {
		t.Fatalf("failure = %v", err)
	}
}

func TestAgentCredentialPlacementAndReclaim(t *testing.T) {
	f := newAgentCredFixture(t)
	alice := f.soloScope(t, "alice")
	use := func(id string) mcp.CredentialUse {
		t.Helper()
		u, err := f.broker.UseAgentCredential(context.Background(), alice, "solo", id, lang.ZH)
		if err != nil {
			t.Fatalf("use %s: %v", id, err)
		}
		return u
	}

	api := f.create(t, CredentialInput{SecretKind: models.AgentCredentialAPIKey, Name: "API",
		Fields: map[string]string{"envKey": "SERVICE_TOKEN"}, Secrets: map[string]string{"value": "it's-a-token-123"}})
	u := use(api.ID)
	envFile := ".grasp/credentials/" + credentialSlug(api.ID) + ".env"
	if u.Files[0] != "~/"+envFile || !strings.Contains(u.Usage, "source") {
		t.Fatalf("api use = %+v", u)
	}
	out, err := exec.Command("bash", "-c", "source "+filepath.Join(f.runner.home, envFile)+" && printf %s \"$SERVICE_TOKEN\"").Output()
	if err != nil || string(out) != "it's-a-token-123" {
		t.Fatalf("sourced value = %q %v", out, err)
	}

	kube := filepath.Join(f.runner.home, ".kube", "config")
	if err := os.MkdirAll(filepath.Dir(kube), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kube, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	file := f.create(t, CredentialInput{SecretKind: models.AgentCredentialFile, Name: "Kube",
		Fields: map[string]string{"path": "~/.kube/config"}, Secrets: map[string]string{"content": "apiVersion: v1\nkind: Config\n"}})
	use(file.ID)
	use(file.ID)
	if got := f.read(t, ".kube/config"); got != "apiVersion: v1\nkind: Config\n" {
		t.Fatalf("kubeconfig = %q", got)
	}
	if got := f.read(t, ".kube/config.grasp-bak"); got != "original" {
		t.Fatalf("backup = %q", got)
	}
	// Moving the path takes the old one back before writing the new one.
	if _, err := f.creds.Update(file.ID, CredentialInput{Fields: map[string]string{"path": "~/.config/app/creds"}}); err != nil {
		t.Fatal(err)
	}
	if got := f.read(t, ".kube/config"); got != "original" {
		t.Fatalf("original not restored on path change: %q", got)
	}
	f.missing(t, ".kube/config.grasp-bak")
	use(file.ID)
	if got := f.read(t, ".config/app/creds"); !strings.HasPrefix(got, "apiVersion") {
		t.Fatalf("moved file = %q", got)
	}

	sshKey := testPrivateKey(t, "pass phrase")
	if err := os.MkdirAll(filepath.Join(f.runner.home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.runner.home, ".ssh", "config"), []byte("Host *\n  User someone\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ssh := f.create(t, CredentialInput{SecretKind: models.AgentCredentialSSH, Name: "Prod box",
		Fields:  map[string]string{"host": "10.0.0.5", "port": "2222", "user": "deploy", "knownHosts": "10.0.0.5 ssh-ed25519 AAAAC3Nza"},
		Secrets: map[string]string{"privateKey": sshKey, "passphrase": "pass phrase"}})
	u = use(ssh.ID)
	use(ssh.ID)
	alias := sshHostAlias(ssh.ID)
	if !strings.Contains(u.Usage, "ssh "+alias) {
		t.Fatalf("ssh usage = %q", u.Usage)
	}
	cfg := f.read(t, ".ssh/config")
	if !strings.HasPrefix(cfg, "# >>> grasp "+ssh.ID+"\nHost "+alias+"\n  HostName 10.0.0.5\n  User deploy\n  Port 2222\n") ||
		strings.Count(cfg, "Host "+alias) != 1 || !strings.Contains(cfg, "Host *\n  User someone") || !strings.Contains(cfg, "StrictHostKeyChecking yes") {
		t.Fatalf("ssh config = %q", cfg)
	}
	keyPath := filepath.Join(f.runner.home, ".ssh", "grasp_"+credentialSlug(ssh.ID))
	if out, err := exec.Command("ssh-keygen", "-y", "-P", "", "-f", keyPath).CombinedOutput(); err != nil {
		t.Fatalf("placed key still needs the passphrase: %v %s", err, out)
	}
	if got := f.read(t, ".ssh/grasp_"+credentialSlug(ssh.ID)+".known_hosts"); !strings.Contains(got, "AAAAC3Nza") {
		t.Fatalf("known_hosts = %q", got)
	}

	var count int64
	f.db.Model(&models.AgentCredentialPlacement{}).Count(&count)
	if count != 3 {
		t.Fatalf("placements = %d", count)
	}
	if err := f.creds.Revoke(api.ID); err != nil {
		t.Fatal(err)
	}
	f.missing(t, envFile)
	if err := f.creds.Remove(ssh.ID); err != nil {
		t.Fatal(err)
	}
	f.missing(t, ".ssh/grasp_"+credentialSlug(ssh.ID))
	if cfg := f.read(t, ".ssh/config"); cfg != "Host *\n  User someone\n" {
		t.Fatalf("ssh config after reclaim = %q", cfg)
	}
	// A stopped sandbox keeps its disk (an E2B pause): the change waits and is
	// taken back when it runs again.
	f.db.Model(&models.Sandbox{}).Where("run_id = ?", alice).Update("status", "stopped")
	before := len(f.runner.scripts)
	f.broker.Reclaim(file.ID)
	var pending models.AgentCredentialPlacement
	if f.db.First(&pending, "credential_id = ?", file.ID).Error != nil || !pending.ReclaimPending || len(f.runner.scripts) != before {
		t.Fatalf("pending = %+v scripts=%d", pending, len(f.runner.scripts)-before)
	}
	if got := f.read(t, ".config/app/creds"); got == "" {
		t.Fatal("stopped sandbox touched")
	}
	f.db.Model(&models.Sandbox{}).Where("run_id = ?", alice).Update("status", "running")
	if err := f.broker.ReclaimPending(t.Context(), "sbx-other"); err != nil {
		t.Fatal(err)
	}
	if f.read(t, ".config/app/creds") == "" {
		t.Fatal("another sandbox's resume reclaimed it")
	}
	f.runner.fail = errors.New("cleanup unavailable")
	if err := f.broker.ReclaimPending(t.Context(), "sbx-alice"); err == nil {
		t.Fatal("pending cleanup succeeded while the sandbox was unavailable")
	}
	f.runner.fail = nil
	if err := f.broker.ReclaimPending(t.Context(), "sbx-alice"); err != nil {
		t.Fatal(err)
	}
	f.missing(t, ".config/app/creds")
	f.db.Model(&models.AgentCredentialPlacement{}).Count(&count)
	if count != 0 {
		t.Fatalf("placements = %d", count)
	}

	// A failed reclaim stays pending; using the credential again clears it.
	use(file.ID)
	f.runner.fail = errors.New("ssh down")
	if _, err := f.creds.Update(file.ID, CredentialInput{Fields: map[string]string{"path": "~/.config/app/creds2"}}); err != nil {
		t.Fatal(err)
	}
	placement := func() models.AgentCredentialPlacement {
		t.Helper()
		var p models.AgentCredentialPlacement
		if err := f.db.First(&p, "credential_id = ?", file.ID).Error; err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := placement(); !p.ReclaimPending || strings.Join(p.Entries, ",") != "restore:~/.config/app/creds" {
		t.Fatalf("failed reclaim = %+v", p)
	}
	f.runner.fail = nil
	use(file.ID)
	if p := placement(); p.ReclaimPending || strings.Join(p.Entries, ",") != "restore:~/.config/app/creds2" {
		t.Fatalf("after use = %+v", p)
	}
	f.missing(t, ".config/app/creds")
	// A sandbox that no longer exists took the files with it.
	f.db.Where("run_id = ?", alice).Delete(&models.Sandbox{})
	f.broker.Reclaim(file.ID)
	f.db.Model(&models.AgentCredentialPlacement{}).Count(&count)
	if count != 0 {
		t.Fatalf("placements = %d", count)
	}
}

func TestPendingCredentialReclaimBlocksSandboxHandoff(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.fg.Driver = "e2b"
	f.fg.SetStatus(row.Name, "stopped")
	pending := errors.New("pending cleanup")
	f.sbx.SetBeforeUseHook(func(_ context.Context, name string) error {
		if name != row.Name {
			t.Fatalf("cleanup sandbox = %q", name)
		}
		return pending
	})
	// The first call starts the sandbox. A retry sees it already running.
	for range 2 {
		if sb, _, err := f.sbx.EnsureRunning(t.Context(), row.ID); sb != nil || !errors.Is(err, pending) {
			t.Fatalf("sandbox handoff = %v, %v", sb, err)
		}
	}
	pending = nil
	if sb, _, err := f.sbx.EnsureRunning(t.Context(), row.ID); sb == nil || err != nil {
		t.Fatalf("handoff after cleanup = %v, %v", sb, err)
	}
}

func TestAgentCredentialFileRefusesWorkspace(t *testing.T) {
	f := newAgentCredFixture(t)
	alice := f.soloScope(t, "alice")
	// A symlink in home pointing into the workspace is caught in the sandbox.
	if err := os.Symlink(f.ws, filepath.Join(f.runner.home, "proj")); err != nil {
		t.Fatal(err)
	}
	v := f.create(t, CredentialInput{SecretKind: models.AgentCredentialFile, Name: "Env",
		Fields: map[string]string{"path": "~/proj/.env"}, Secrets: map[string]string{"content": "A=1"}})
	_, err := f.broker.UseAgentCredential(context.Background(), alice, "solo", v.ID, lang.ZH)
	if err == nil || !strings.Contains(err.Error(), "工作目录") {
		t.Fatalf("err = %v", err)
	}
	f.missing(t, "workspace/.env")
}

func TestAgentCredentialTOTP(t *testing.T) {
	// RFC 6238 appendix B, SHA-1 seed "12345678901234567890".
	seed := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924"} {
		got, valid, err := totpCode(seed, time.Unix(unix, 0))
		if err != nil || got != want || valid < 1 || valid > 30 {
			t.Fatalf("t=%d: %s %d %v, want %s", unix, got, valid, err, want)
		}
	}
	if _, _, err := totpCode("!!", time.Now()); err == nil {
		t.Fatal("bad seed accepted")
	}

	f := newAgentCredFixture(t)
	alice := f.soloScope(t, "alice")
	f.broker.now = func() time.Time { return time.Unix(59, 0) }
	in := loginInput("Admin")
	in.Secrets["totpSecret"] = "gezd gnbv gy3t qojq gezd gnbv gy3t qojq"
	v := f.create(t, in)
	plain := f.create(t, loginInput("Plain"))
	code, valid, err := f.broker.AgentCredentialTOTP(alice, "solo", v.ID)
	if err != nil || code != "287082" || valid != 1 {
		t.Fatalf("code=%s valid=%d err=%v", code, valid, err)
	}
	if _, _, err := f.broker.AgentCredentialTOTP(alice, "solo", plain.ID); err == nil {
		t.Fatal("totp without a seed")
	}
	items, _ := f.broker.ListAgentCredentials(alice, "solo", lang.ZH)
	for _, it := range items {
		if it.TOTP != (it.ID == v.ID) {
			t.Fatalf("totp flag = %+v", it)
		}
	}
	use, err := f.broker.UseAgentCredential(context.Background(), alice, "solo", v.ID, lang.ZH)
	if err != nil || !strings.Contains(use.Usage, "get_totp") {
		t.Fatalf("use = %+v %v", use, err)
	}
}

func TestAgentCredentialLiteralsLoadAtStartup(t *testing.T) {
	f := newAgentCredFixture(t)
	v := f.create(t, loginInput("Admin"))
	textutil.AgentSecretLiterals.Drop(v.ID)
	if got := textutil.AgentSecretLiterals.Redact("s3cret-Passw0rd!"); got != "s3cret-Passw0rd!" {
		t.Fatal("drop failed")
	}
	f.creds.LoadAgentSecretLiterals()
	if got := textutil.AgentSecretLiterals.Redact("pw s3cret-Passw0rd!"); got != "pw [REDACTED:Admin]" {
		t.Fatalf("got %q", got)
	}
}
