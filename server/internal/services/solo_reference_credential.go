package services

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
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
	start := total
	if page-1 <= total/credentialReferencePageSize {
		start = (page - 1) * credentialReferencePageSize
	}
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
	return models.MessageReference{}, soloErr(http.StatusNotFound, apperr.CredentialNotFound, "referenced credential unavailable")
}

var agentCredentialKindLabels = map[string]prompts.Key{
	models.AgentCredentialLogin:  prompts.CredentialKindLogin,
	models.AgentCredentialAPIKey: prompts.CredentialKindKey,
	models.AgentCredentialFile:   prompts.CredentialKindFile,
	models.AgentCredentialSSH:    prompts.CredentialKindSSH,
}

// renderCredentialReference names the credential and how to take it. The
// current row is read so a renamed or revoked credential shows as it is now.
func (s *SoloService) renderCredentialReference(l lang.Tag, ref models.MessageReference) string {
	var row models.Credential
	if s.db.Where("id = ? AND purpose = ?", ref.Target, models.CredentialPurposeAgent).First(&row).Error != nil ||
		!validAgentRow(row) || !row.Enabled || row.RevokedAt != nil || strings.TrimSpace(row.ValueEnc) == "" {
		return prompts.Text(l, prompts.CredentialReferenceUnavailable, prompts.Args{"ID": ref.ID, "Title": ref.Title})
	}
	var b strings.Builder
	b.WriteString(prompts.Text(l, prompts.CredentialReferenceEntry, prompts.Args{"ID": ref.ID, "Title": row.Name, "Kind": prompts.Text(l, agentCredentialKindLabels[row.SecretKind], nil)}))
	fields := agentPublicFields(row)
	for _, key := range []string{"url", "username", "envKey", "path", "user", "host"} {
		if v := fields[key]; v != "" {
			fmt.Fprintf(&b, " · %s %s", key, v)
		}
	}
	b.WriteString(")\n")
	if row.Note != "" {
		b.WriteString(prompts.Text(l, prompts.CredentialReferenceNote, prompts.Args{"Note": strings.ReplaceAll(row.Note, "\n", " ")}))
	}
	b.WriteString(prompts.Text(l, prompts.CredentialReferenceUse, prompts.Args{"ID": row.ID}))
	return b.String()
}

func credentialReferenceIndexLine(l lang.Tag, ref models.MessageReference) string {
	return prompts.Text(l, prompts.CredentialReferenceIndex, prompts.Args{"ID": ref.ID, "Title": ref.Title, "Target": ref.Target})
}
