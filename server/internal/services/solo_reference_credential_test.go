package services

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
)

func TestCredentialReferences(t *testing.T) {
	f := newAgentCredFixture(t)
	s := &SoloService{db: f.db}
	shared := f.create(t, loginInput("Admin console"))
	note := "只用于 staging\n不要改密码"
	if _, err := f.creds.Update(shared.ID, CredentialInput{Note: &note}); err != nil {
		t.Fatal(err)
	}
	in := loginInput("My mailbox")
	in.Scope, in.Owner = AgentCredentialScopePersonal, "alice"
	personal := f.create(t, in)
	in = loginInput("Bob mailbox")
	in.Scope, in.Owner = AgentCredentialScopePersonal, "bob"
	bobs := f.create(t, in)

	session := &models.SoloSession{ID: "s1", UserID: "alice"}
	workflow := ReferenceScope("alice", "agent", nil)
	titles := func(row *models.SoloSession, q string) string {
		res, err := s.searchReferences(context.Background(), row, ReferenceSearchQuery{Lane: "credential", Query: q})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, it := range res.Items.([]credentialReferenceItem) {
			if it.Kind != models.ReferenceKindCredential || it.CredentialKind != models.AgentCredentialLogin {
				t.Fatalf("item = %+v", it)
			}
			out = append(out, it.Title)
		}
		return strings.Join(out, ",")
	}
	if got := titles(session, ""); got != "Admin console,My mailbox" {
		t.Fatalf("session lane = %q", got)
	}
	if got := titles(session, "MAIL"); got != "My mailbox" {
		t.Fatalf("query = %q", got)
	}
	if got := titles(workflow, ""); got != "Admin console" {
		t.Fatalf("workflow lane = %q", got)
	}

	last, err := s.searchCredentialReferences(session, ReferenceSearchQuery{Page: math.MaxInt})
	if err != nil || len(last.Items.([]credentialReferenceItem)) != 0 {
		t.Fatalf("past the last page: %+v, %v", last, err)
	}

	refs, err := s.prepareReferences(context.Background(), session, []ReferenceInput{
		{Kind: models.ReferenceKindCredential, Target: shared.ID},
		{Kind: models.ReferenceKindCredential, Target: shared.ID},
		{Kind: models.ReferenceKindCredential, Target: personal.ID},
	})
	if err != nil || len(refs) != 2 || refs[0].Title != "Admin console" || refs[0].State != models.AgentCredentialLogin {
		t.Fatalf("refs = %+v %v", refs, err)
	}
	for _, target := range []string{bobs.ID, "cred-missing"} {
		if _, err := s.prepareReferences(context.Background(), session, []ReferenceInput{{Kind: models.ReferenceKindCredential, Target: target}}); err == nil {
			t.Fatalf("attached %s", target)
		}
	}
	if _, err := s.PrepareScopedReferences(context.Background(), workflow, []ReferenceInput{{Kind: models.ReferenceKindCredential, Target: personal.ID}}); err == nil {
		t.Fatal("workflow attached a personal credential")
	}

	block := s.renderReferenceBlock(lang.ZH, refs)
	for _, want := range []string{refs[0].ID, "凭据「Admin console」(账号密码", "username agent-bot", "使用说明：只用于 staging 不要改密码", `use_credential(id="` + shared.ID + `")`} {
		if !strings.Contains(block, want) {
			t.Fatalf("block misses %q:\n%s", want, block)
		}
	}
	if en := s.renderReferenceBlock(lang.EN, refs); !strings.Contains(en, `Credential "Admin console" (Login`) || !strings.Contains(en, "Usage note:") {
		t.Fatalf("English credential reference:\n%s", en)
	}

	if strings.Contains(block, "s3cret") || strings.Contains(block, "gh pr") {
		t.Fatalf("block leaks or treats it as GitHub:\n%s", block)
	}
	if err := f.creds.Revoke(shared.ID); err != nil {
		t.Fatal(err)
	}
	if block := s.renderReferenceBlock(lang.ZH, refs[:1]); !strings.Contains(block, "已被删除或停用") {
		t.Fatalf("revoked block:\n%s", block)
	}
	index := renderReferenceIndex(lang.ZH, []models.SoloMessage{{References: refs}})
	if !strings.Contains(index, `凭据「My mailbox」：grasp-tool.use_credential(id="`+personal.ID+`")`) {
		t.Fatalf("index:\n%s", index)
	}
}

func TestReadCredentialReferenceHint(t *testing.T) {
	svc, db, sb := conversationHistoryFixture(t)
	refs := []models.MessageReference{{ID: "ref-cred", Kind: models.ReferenceKindCredential, Target: "cred-abc", Title: "Admin"}}
	seedSoloMessages(t, db, sb.ThreadID, time.Now(), models.SoloMessage{ID: "c1", Role: "user", Content: "用 @Admin 登录", References: refs})
	_, err := svc.ReadReference(sb.RunID, "ref-cred", mcp.ConversationHistoryRequest{View: "summary", Limit: 5})
	var hint *mcp.ReferenceHintError
	if !errors.As(err, &hint) || !strings.Contains(hint.Hint, `use_credential(id="cred-abc")`) {
		t.Fatalf("err = %v", err)
	}
}
