package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// agentCredentialDir holds the env and login files use_credential writes.
const agentCredentialDir = "~/.grasp/credentials"

const (
	credentialPlaceTimeout   = 30 * time.Second
	credentialReclaimTimeout = 10 * time.Second
)

// SandboxScriptRunner runs a bash script on a named sandbox (sandbox.Manager).
type SandboxScriptRunner interface {
	ExecScript(ctx context.Context, id string, timeout time.Duration, interpreter, script string) (string, error)
}

// AgentCredentialBroker places Agent credentials into the sandbox of a Solo
// session or workflow node on request, and takes them back when they change.
type AgentCredentialBroker struct {
	db *gorm.DB
	// sandboxOf resolves the live sandbox serving a run scope's node.
	sandboxOf    func(runID, nodeID string) (models.Sandbox, bool)
	runner       SandboxScriptRunner
	audit        *AuditService
	workspaceDir string
	now          func() time.Time
}

// NewAgentCredentialBroker builds the broker. workspaceDir is the sandbox
// workspace that credential files must stay out of.
func NewAgentCredentialBroker(db *gorm.DB, sandboxOf func(runID, nodeID string) (models.Sandbox, bool), runner SandboxScriptRunner, audit *AuditService, workspaceDir string) *AgentCredentialBroker {
	return &AgentCredentialBroker{db: db, sandboxOf: sandboxOf, runner: runner, audit: audit, workspaceDir: workspaceDir, now: time.Now}
}

// agentScope is the sandbox and owner a credential call acts for.
type agentScope struct {
	sandbox models.Sandbox
	// viewer is the Solo session's user; workflow runs have none and see
	// shared credentials only.
	viewer string
}

func (b *AgentCredentialBroker) scope(runID, nodeID string) (agentScope, error) {
	row, ok := b.sandboxOf(runID, nodeID)
	if !ok || strings.TrimSpace(row.Name) == "" {
		return agentScope{}, prompts.NewError(prompts.CredentialSandboxUnavailable, nil)
	}
	sc := agentScope{sandbox: row}
	if strings.HasPrefix(runID, models.SoloArtifactRunPrefix) {
		var session models.SoloSession
		if row.ThreadID == "" || b.db.Select("id", "user_id").Where("id = ?", row.ThreadID).First(&session).Error != nil || session.UserID == "" {
			return agentScope{}, prompts.NewError(prompts.CredentialSessionUnavailable, nil)
		}
		sc.viewer = session.UserID
	}
	return sc, nil
}

func (b *AgentCredentialBroker) visibleRows(sc agentScope) ([]models.Credential, error) {
	owners := []string{""}
	if sc.viewer != "" {
		owners = append(owners, sc.viewer)
	}
	var rows []models.Credential
	err := b.db.Where("purpose = ? AND enabled = ? AND revoked_at IS NULL AND owner_user_id IN ?", models.CredentialPurposeAgent, true, owners).
		Order("name asc").Find(&rows).Error
	out := rows[:0]
	for _, row := range rows {
		if validAgentRow(row) && strings.TrimSpace(row.ValueEnc) != "" {
			out = append(out, row)
		}
	}
	return out, err
}

func (b *AgentCredentialBroker) credential(sc agentScope, id string) (models.Credential, error) {
	var row models.Credential
	if !isAgentCredentialID(id) || b.db.Where("id = ? AND purpose = ?", id, models.CredentialPurposeAgent).First(&row).Error != nil ||
		!validAgentRow(row) || !row.Enabled || row.RevokedAt != nil || strings.TrimSpace(row.ValueEnc) == "" ||
		!agentCredentialVisible(row, sc.viewer) {
		return models.Credential{}, mcp.ErrCredentialUnavailable
	}
	return row, nil
}

func (b *AgentCredentialBroker) placement(credentialID, sandboxName string) (models.AgentCredentialPlacement, bool) {
	var p models.AgentCredentialPlacement
	err := b.db.Where("credential_id = ? AND sandbox_name = ?", credentialID, sandboxName).First(&p).Error
	return p, err == nil
}

// ListAgentCredentials lists what the scope may use, without secrets.
func (b *AgentCredentialBroker) ListAgentCredentials(runID, nodeID string, l lang.Tag) ([]mcp.AgentCredential, error) {
	sc, err := b.scope(runID, nodeID)
	if err != nil {
		return nil, err
	}
	rows, err := b.visibleRows(sc)
	if err != nil {
		return nil, err
	}
	out := make([]mcp.AgentCredential, 0, len(rows))
	for _, row := range rows {
		item := mcp.AgentCredential{ID: row.ID, Name: row.Name, Kind: row.SecretKind, Scope: agentCredentialScope(row), Note: row.Note,
			Fields: agentToolFields(row), TOTP: agentHasSecret(row, "totpSecret")}
		if p, ok := b.placement(row.ID, sc.sandbox.Name); ok && !p.ReclaimPending && p.Revision == row.SecretRevision {
			use := describeAgentCredentialUse(l, row)
			item.InSandbox = &use
		}
		out = append(out, item)
	}
	return out, nil
}

// UseAgentCredential writes one credential into the scope's sandbox.
func (b *AgentCredentialBroker) UseAgentCredential(ctx context.Context, runID, nodeID, credentialID string, l lang.Tag) (mcp.CredentialUse, error) {
	sc, err := b.scope(runID, nodeID)
	if err != nil {
		return mcp.CredentialUse{}, err
	}
	row, err := b.credential(sc, credentialID)
	if err != nil {
		return mcp.CredentialUse{}, err
	}
	secrets, err := decryptAgentSecrets(row)
	if err != nil {
		log.Warn().Err(err).Str("credential", row.ID).Msg("agent credential undecryptable")
		return mcp.CredentialUse{}, prompts.NewError(prompts.CredentialDecryptFailed, nil)
	}
	previous, _ := b.placement(row.ID, sc.sandbox.Name)
	var script strings.Builder
	script.WriteString(scriptPrelude)
	entries, err := placeScript(&script, row, secrets, b.workspaceDir, previous.Entries)
	if err != nil {
		return mcp.CredentialUse{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, credentialPlaceTimeout)
	defer cancel()
	if out, err := b.runner.ExecScript(ctx, sc.sandbox.Name, credentialPlaceTimeout, "bash", script.String()); err != nil {
		log.Warn().Err(err).Str("credential", row.ID).Str("sandbox", sc.sandbox.Name).Msg("agent credential placement failed")
		if strings.Contains(out, "grasp:path-in-workspace") {
			return mcp.CredentialUse{}, prompts.NewError(prompts.CredentialPathInWorkspace, nil)
		}
		return mcp.CredentialUse{}, prompts.NewError(prompts.CredentialWriteFailed, nil)
	}
	now := b.now()
	p := models.AgentCredentialPlacement{ID: "acp-" + uuid.NewString()[:12], CredentialID: row.ID, SandboxName: sc.sandbox.Name,
		ScopeID: runID, NodeID: nodeID, Revision: row.SecretRevision, Entries: entries, CreatedAt: now, UpdatedAt: now}
	if err := b.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "credential_id"}, {Name: "sandbox_name"}},
		DoUpdates: clause.AssignmentColumns([]string{"scope_id", "node_id", "revision", "entries", "reclaim_pending", "updated_at"}),
	}).Create(&p).Error; err != nil {
		log.Warn().Err(err).Str("credential", row.ID).Msg("record agent credential placement")
	}
	b.recordUse(sc, row, runID, nodeID, mcp.CredentialToolUse)
	return describeAgentCredentialUse(l, row), nil
}

// AgentCredentialTOTP computes the current one-time code of a login credential.
func (b *AgentCredentialBroker) AgentCredentialTOTP(runID, nodeID, credentialID string) (string, int, error) {
	sc, err := b.scope(runID, nodeID)
	if err != nil {
		return "", 0, err
	}
	row, err := b.credential(sc, credentialID)
	if err != nil {
		return "", 0, err
	}
	secrets, err := decryptAgentSecrets(row)
	if err != nil || secrets["totpSecret"] == "" {
		return "", 0, prompts.NewError(prompts.CredentialOTPMissing, nil)
	}
	code, valid, err := totpCode(secrets["totpSecret"], b.now())
	if err != nil {
		return "", 0, prompts.NewError(prompts.CredentialOTPInvalid, nil)
	}
	b.recordUse(sc, row, runID, nodeID, mcp.CredentialToolTOTP)
	return code, valid, nil
}

func (b *AgentCredentialBroker) recordUse(sc agentScope, row models.Credential, runID, nodeID, tool string) {
	if b.audit == nil {
		return
	}
	if nodeID == "mcp" {
		nodeID = ""
	}
	b.audit.Record(AuditRecord{
		Actor: ActorFromUsername(sc.viewer), CallerKind: models.CallerKindSystem,
		Action: models.AuditActionCredentialUse, ResourceType: "credential", ResourceID: row.ID,
		RunID: runID, NodeID: nodeID, Outcome: models.AuditOutcomeOK,
		Summary: "Agent used credential " + row.Name,
		Payload: map[string]any{"tool": tool, "name": row.Name, "kind": row.SecretKind, "sandbox": sc.sandbox.Name, "revision": row.SecretRevision},
	})
}

// Reclaim removes a credential from every running sandbox that holds it and
// forgets the placements. A sandbox that is gone took the files with it; one
// that is stopped, or did not answer, is reclaimed when it runs again.
func (b *AgentCredentialBroker) Reclaim(credentialID string) {
	var rows []models.AgentCredentialPlacement
	if b.db.Where("credential_id = ?", credentialID).Find(&rows).Error != nil {
		return
	}
	for _, p := range rows {
		var sb models.Sandbox
		err := b.db.Select("name", "status").Where("name = ?", p.SandboxName).First(&sb).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			b.db.Delete(&models.AgentCredentialPlacement{}, "id = ?", p.ID)
			continue
		}
		if err == nil && sb.Status == "running" {
			if err := b.reclaimPlacement(context.Background(), p); err == nil {
				continue
			}
		}
		b.db.Model(&models.AgentCredentialPlacement{}).Where("id = ?", p.ID).Update("reclaim_pending", true)
	}
}

// ReclaimPending retries outstanding cleanup before a sandbox can be used.
func (b *AgentCredentialBroker) ReclaimPending(ctx context.Context, sandboxName string) error {
	var rows []models.AgentCredentialPlacement
	if err := b.db.WithContext(ctx).Where("sandbox_name = ? AND reclaim_pending = ?", sandboxName, true).Find(&rows).Error; err != nil {
		return err
	}
	for _, p := range rows {
		if err := b.reclaimPlacement(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

func (b *AgentCredentialBroker) reclaimPlacement(ctx context.Context, p models.AgentCredentialPlacement) error {
	ctx, cancel := context.WithTimeout(ctx, credentialReclaimTimeout)
	defer cancel()
	if _, err := b.runner.ExecScript(ctx, p.SandboxName, credentialReclaimTimeout, "bash", scriptPrelude+reclaimScript(p.Entries)); err != nil {
		log.Warn().Err(err).Str("credential", p.CredentialID).Str("sandbox", p.SandboxName).Msg("agent credential reclaim failed")
		return fmt.Errorf("reclaim credential %s: %w", p.CredentialID, err)
	}
	return b.db.Delete(&models.AgentCredentialPlacement{}, "id = ?", p.ID).Error
}

// --- what the Agent sees -----------------------------------------------------

func agentHasSecret(row models.Credential, field string) bool {
	list, _ := row.Metadata[agentSecretFieldsKey].([]any)
	for _, v := range list {
		if v == field {
			return true
		}
	}
	if strs, ok := row.Metadata[agentSecretFieldsKey].([]string); ok {
		for _, v := range strs {
			if v == field {
				return true
			}
		}
	}
	return false
}

// agentToolFields are the non-secret fields an Agent may read. known_hosts
// text is omitted; it only matters inside the sandbox.
func agentToolFields(row models.Credential) map[string]any {
	out := map[string]any{}
	for k, v := range agentPublicFields(row) {
		if k != "knownHosts" {
			out[k] = v
		}
	}
	return out
}

func credentialSlug(id string) string { return strings.TrimPrefix(id, "cred-") }

func sshHostAlias(id string) string { return "grasp-" + credentialSlug(id) }

func describeAgentCredentialUse(l lang.Tag, row models.Credential) mcp.CredentialUse {
	use := mcp.CredentialUse{ID: row.ID, Name: row.Name, Kind: row.SecretKind, Fields: agentToolFields(row)}
	fields := agentPublicFields(row)
	slug := credentialSlug(row.ID)
	switch row.SecretKind {
	case models.AgentCredentialAPIKey:
		file := agentCredentialDir + "/" + slug + ".env"
		use.Files = []string{file}
		use.Usage = prompts.Text(l, prompts.CredentialUsageKey, prompts.Args{"File": file, "EnvKey": fields["envKey"]})
	case models.AgentCredentialLogin:
		file := agentCredentialDir + "/" + slug + ".json"
		use.Files = []string{file}
		use.Usage = prompts.Text(l, prompts.CredentialUsageLogin, prompts.Args{"URL": fields["url"], "User": fields["username"], "File": file})
		if agentHasSecret(row, "totpSecret") {
			use.Usage += prompts.Text(l, prompts.CredentialUsageOTP, prompts.Args{"ID": row.ID})
		}
	case models.AgentCredentialFile:
		use.Files = []string{fields["path"]}
		use.Usage = prompts.Text(l, prompts.CredentialUsageFile, prompts.Args{"Path": fields["path"]})
	case models.AgentCredentialSSH:
		use.Files = []string{"~/.ssh/grasp_" + slug}
		use.Usage = prompts.Text(l, prompts.CredentialUsageSSH, prompts.Args{"Alias": sshHostAlias(row.ID), "User": fields["user"], "Host": fields["host"]})
	}
	return use
}

// --- sandbox scripts ---------------------------------------------------------

const scriptPrelude = "set -eu\numask 077\n"

// homeExpr turns "~/a b" into a shell word that expands only $HOME.
func homeExpr(p string) string {
	return `"$HOME"/` + shellSingleQuote(strings.TrimPrefix(p, "~/"))
}

func shellSingleQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// writeFileScript writes content to the path held in shell variable $f,
// atomically and with mode 0600.
func writeFileScript(b *strings.Builder, content []byte) {
	b.WriteString("mkdir -p \"$(dirname \"$f\")\"\n")
	b.WriteString("t=\"$f.grasp-tmp.$$\"\n")
	b.WriteString("base64 -d > \"$t\" <<'GRASP_EOF'\n")
	b.WriteString(base64.StdEncoding.EncodeToString(content))
	b.WriteString("\nGRASP_EOF\n")
	b.WriteString("chmod 600 \"$t\"\nmv -f \"$t\" \"$f\"\n")
}

func setPath(b *strings.Builder, p string) {
	b.WriteString("f=" + homeExpr(p) + "\n")
}

// agentPlacementEntries are the cleanup entries placing row produces.
func agentPlacementEntries(row models.Credential) []string {
	slug := credentialSlug(row.ID)
	switch row.SecretKind {
	case models.AgentCredentialAPIKey:
		return []string{"rm:" + agentCredentialDir + "/" + slug + ".env"}
	case models.AgentCredentialLogin:
		return []string{"rm:" + agentCredentialDir + "/" + slug + ".json"}
	case models.AgentCredentialFile:
		return []string{"restore:" + agentPublicFields(row)["path"]}
	case models.AgentCredentialSSH:
		entries := []string{"rm:~/.ssh/grasp_" + slug}
		if agentPublicFields(row)["knownHosts"] != "" {
			entries = append(entries, "rm:~/.ssh/grasp_"+slug+".known_hosts")
		}
		return append(entries, "sshblock:"+row.ID)
	}
	return nil
}

// placeScript appends the commands writing row into a sandbox and returns the
// cleanup entries. previous are the entries an earlier placement in the same
// sandbox left: those no longer produced are taken back first, and a file
// already backed up is overwritten without a second backup.
func placeScript(b *strings.Builder, row models.Credential, secrets map[string]string, workspaceDir string, previous []string) ([]string, error) {
	fields := agentPublicFields(row)
	slug := credentialSlug(row.ID)
	if !isAgentCredentialID(row.ID) {
		return nil, prompts.NewError(prompts.CredentialIDInvalid, nil)
	}
	next := agentPlacementEntries(row)
	keep := map[string]bool{}
	for _, e := range next {
		keep[e] = true
	}
	var stale []string
	replacing := false
	for _, e := range previous {
		if keep[e] {
			replacing = replacing || strings.HasPrefix(e, "restore:")
			continue
		}
		stale = append(stale, e)
	}
	b.WriteString(reclaimScript(stale))
	b.WriteString("mkdir -p \"$HOME/.grasp/credentials\"\nchmod 700 \"$HOME/.grasp\" \"$HOME/.grasp/credentials\"\n")
	switch row.SecretKind {
	case models.AgentCredentialAPIKey:
		file := agentCredentialDir + "/" + slug + ".env"
		setPath(b, file)
		writeFileScript(b, []byte("export "+fields["envKey"]+"="+shellSingleQuote(secrets["value"])+"\n"))
		return next, nil
	case models.AgentCredentialLogin:
		file := agentCredentialDir + "/" + slug + ".json"
		data, err := json.MarshalIndent(map[string]string{"url": fields["url"], "username": fields["username"], "password": secrets["password"]}, "", "  ")
		if err != nil {
			return nil, err
		}
		setPath(b, file)
		writeFileScript(b, append(data, '\n'))
		return next, nil
	case models.AgentCredentialFile:
		path, err := normalizeAgentFilePath(fields["path"])
		if err != nil {
			return nil, err
		}
		setPath(b, path)
		ws := strings.TrimRight(workspaceDir, "/")
		if ws == "" {
			ws = "/root/workspace"
		}
		b.WriteString("ws=" + shellSingleQuote(ws) + "\n")
		b.WriteString(`case "$(realpath -m "$f")/" in "$(realpath -m "$ws")"/*) echo grasp:path-in-workspace >&2; exit 3;; esac` + "\n")
		if !replacing {
			b.WriteString("if [ -e \"$f\" ] && [ ! -e \"$f.grasp-bak\" ]; then mv -f \"$f\" \"$f.grasp-bak\"; fi\n")
		}
		writeFileScript(b, []byte(secrets["content"]))
		return next, nil
	case models.AgentCredentialSSH:
		key := "~/.ssh/grasp_" + slug
		known := key + ".known_hosts"
		b.WriteString("mkdir -p \"$HOME/.ssh\"\nchmod 700 \"$HOME/.ssh\"\n")
		setPath(b, key)
		writeFileScript(b, []byte(secrets["privateKey"]))
		if pp := secrets["passphrase"]; pp != "" {
			b.WriteString("pp=$(base64 -d <<'GRASP_EOF'\n" + base64.StdEncoding.EncodeToString([]byte(pp)) + "\nGRASP_EOF\n)\n")
			b.WriteString("ssh-keygen -q -p -P \"$pp\" -N '' -f \"$f\" >/dev/null\nunset pp\n")
		}
		var block strings.Builder
		alias := sshHostAlias(row.ID)
		fmt.Fprintf(&block, "# >>> grasp %s\nHost %s\n  HostName %s\n  User %s\n", row.ID, alias, fields["host"], fields["user"])
		if port := fields["port"]; port != "" {
			fmt.Fprintf(&block, "  Port %s\n", port)
		}
		fmt.Fprintf(&block, "  IdentityFile %s\n  IdentitiesOnly yes\n", key)
		if kh := fields["knownHosts"]; kh != "" {
			setPath(b, known)
			writeFileScript(b, []byte(kh+"\n"))
			fmt.Fprintf(&block, "  UserKnownHostsFile %s\n  StrictHostKeyChecking yes\n", known)
		} else {
			block.WriteString("  StrictHostKeyChecking accept-new\n")
		}
		fmt.Fprintf(&block, "# <<< grasp %s\n", row.ID)
		// Prepend the block: ssh takes the first value of each option, so a
		// later "Host *" in the user's config does not override it.
		b.WriteString("c=\"$HOME/.ssh/config\"\ntouch \"$c\"\nchmod 600 \"$c\"\n")
		b.WriteString("{ base64 -d <<'GRASP_EOF'\n" + base64.StdEncoding.EncodeToString([]byte(block.String())) + "\nGRASP_EOF\n")
		b.WriteString(sshBlockFilter(row.ID) + " \"$c\"; } > \"$c.grasp-tmp.$$\"\nmv -f \"$c.grasp-tmp.$$\" \"$c\"\n")
		return next, nil
	}
	return nil, ErrCredentialPurpose
}

// sshBlockFilter prints a config without the credential's managed block.
func sshBlockFilter(id string) string {
	return "awk -v b=" + shellSingleQuote("# >>> grasp "+id) + " -v e=" + shellSingleQuote("# <<< grasp "+id) +
		" '$0==b{skip=1;next} $0==e{skip=0;next} !skip'"
}

// reclaimScript removes what entries placed and puts backed-up originals back.
func reclaimScript(entries []string) string {
	var b strings.Builder
	for _, e := range entries {
		kind, arg, _ := strings.Cut(e, ":")
		switch kind {
		case "rm":
			if p, ok := reclaimPath(arg); ok {
				b.WriteString("rm -f " + homeExpr(p) + "\n")
			}
		case "restore":
			p, ok := reclaimPath(arg)
			if !ok {
				continue
			}
			setPath(&b, p)
			b.WriteString("if [ -e \"$f.grasp-bak\" ]; then mv -f \"$f.grasp-bak\" \"$f\"; else rm -f \"$f\"; fi\n")
		case "sshblock":
			if isAgentCredentialID(arg) {
				b.WriteString("c=\"$HOME/.ssh/config\"\nif [ -f \"$c\" ]; then " + sshBlockFilter(arg) + " \"$c\" > \"$c.grasp-tmp.$$\" && mv -f \"$c.grasp-tmp.$$\" \"$c\"; fi\n")
			}
		}
	}
	return b.String()
}

// reclaimPath accepts only the paths placeScript produces.
func reclaimPath(p string) (string, bool) {
	rest, ok := strings.CutPrefix(p, "~/")
	if !ok || rest == "" {
		return "", false
	}
	for _, seg := range strings.Split(rest, "/") {
		if seg == "." || seg == ".." || !agentPathSegPattern.MatchString(seg) {
			return "", false
		}
	}
	return p, true
}
