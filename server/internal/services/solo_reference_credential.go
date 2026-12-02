package services

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/cocofhu/grasp/internal/models"
)

const credentialReferencePageSize = 20

type credentialReferenceItem struct {
	Kind           string `json:"kind"`
	Target         string `json:"target"`
	Title          string `json:"title"`
	CredentialKind string `json:"credentialKind"`
	Scope          string `json:"scope"`
	Note           string `json:"note,omitempty"`
}

// referenceCredentialOwners are the owners whose Agent credentials a scope
// may attach: shared ones, plus the user's own in a Solo session. Workflow
// runs use shared credentials only.
func referenceCredentialOwners(row *models.SoloSession) []string {
	owners := []string{""}
	if !row.WorkflowScope && row.UserID != "" {
		owners = append(owners, row.UserID)
	}
	return owners
}

func (s *SoloService) usableAgentCredentials(row *models.SoloSession) ([]models.Credential, error) {
	var rows []models.Credential
	err := s.db.Where("purpose = ? AND enabled = ? AND revoked_at IS NULL AND owner_user_id IN ?",
		models.CredentialPurposeAgent, true, referenceCredentialOwners(row)).Find(&rows).Error
	out := rows[:0]
	for _, r := range rows {
		if validAgentRow(r) && strings.TrimSpace(r.ValueEnc) != "" {
			out = append(out, r)
		}
	}
	return out, err
}

func (s *SoloService) searchCredentialReferences(row *models.SoloSession, q ReferenceSearchQuery) (ReferenceSearchResult, error) {
	rows, err := s.usableAgentCredentials(row)
	if err != nil {
		return ReferenceSearchResult{}, err
	}
	term := strings.ToLower(strings.TrimSpace(q.Query))
	items := []credentialReferenceItem{}
	for _, r := range rows {
		if term != "" && !strings.Contains(strings.ToLower(r.Name), term) {
			continue
		}
		items = append(items, credentialReferenceItem{Kind: models.ReferenceKindCredential, Target: r.ID, Title: r.Name,
			CredentialKind: r.SecretKind, Scope: agentCredentialScope(r), Note: r.Note})
	}
	sort.SliceStable(items, func(i, j int) bool { return strings.ToLower(items[i].Title) < strings.ToLower(items[j].Title) })
	page := max(q.Page, 1)
	total := len(items)
	res := ReferenceSearchResult{Lane: "credential", Total: &total, Source: "search"}
	start := min((page-1)*credentialReferencePageSize, total)
	end := min(start+credentialReferencePageSize, total)
	if end < total {
		res.NextPage = page + 1
	}
	res.Items = items[start:end]
	return res, nil
}

func (s *SoloService) prepareCredentialReference(row *models.SoloSession, target string) (models.MessageReference, error) {
	rows, err := s.usableAgentCredentials(row)
	if err != nil {
		return models.MessageReference{}, err
	}
	for _, r := range rows {
		if r.ID == target {
			return models.MessageReference{Kind: models.ReferenceKindCredential, Target: r.ID, Title: r.Name, State: r.SecretKind}, nil
		}
	}
	return models.MessageReference{}, soloErr(http.StatusNotFound, "reference_not_found", "引用的凭据不存在或不可用")
}

var agentCredentialKindLabels = map[string]string{
	models.AgentCredentialLogin:  "账号密码",
	models.AgentCredentialAPIKey: "API Key",
	models.AgentCredentialFile:   "配置文件",
	models.AgentCredentialSSH:    "SSH 私钥",
}

// renderCredentialReference names the credential and how to take it. The
// current row is read so a renamed or revoked credential shows as it is now.
func (s *SoloService) renderCredentialReference(ref models.MessageReference) string {
	var row models.Credential
	if s.db.Where("id = ? AND purpose = ?", ref.Target, models.CredentialPurposeAgent).First(&row).Error != nil ||
		!validAgentRow(row) || !row.Enabled || row.RevokedAt != nil || strings.TrimSpace(row.ValueEnc) == "" {
		return fmt.Sprintf("- %s  凭据「%s」⚠ 已被删除或停用，无法取用\n", ref.ID, ref.Title)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "- %s  凭据「%s」(%s", ref.ID, row.Name, agentCredentialKindLabels[row.SecretKind])
	fields := agentPublicFields(row)
	for _, key := range []string{"url", "username", "envKey", "path", "user", "host"} {
		if v := fields[key]; v != "" {
			fmt.Fprintf(&b, " · %s %s", key, v)
		}
	}
	b.WriteString(")\n")
	if row.Note != "" {
		b.WriteString("  使用说明：" + strings.ReplaceAll(row.Note, "\n", " ") + "\n")
	}
	fmt.Fprintf(&b, "  取用：grasp-tool.use_credential(id=%q)，只返回文件位置和用法；不要在回复里输出凭据内容\n", row.ID)
	return b.String()
}

func credentialReferenceIndexLine(ref models.MessageReference) string {
	return fmt.Sprintf("- %s  凭据「%s」：grasp-tool.use_credential(id=%q)", ref.ID, ref.Title, ref.Target)
}
