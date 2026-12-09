package resident

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/chatcmd"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
	"gorm.io/gorm"
)

func TestPreviewGuestSkillPromptUsesResidentAndFrozenLanguage(t *testing.T) {
	db := newTestDB(t)
	s := newSandboxService(t, db, &dockerState{})
	row := models.Sandbox{ID: 8, Profile: "agentA", Purpose: models.SandboxPurposeSolo, ThreadID: "guest-solo"}
	if err := db.Create(&models.SoloSession{ID: row.ThreadID, AgentLanguage: string(lang.EN)}).Error; err != nil {
		t.Fatal(err)
	}
	const configuredRoot = "/root/guest-config"
	const residentRoot = "/root/resident-config"
	agent, ok := s.skills.Get(row.Profile)
	if !ok {
		t.Fatal("fixture agent missing")
	}
	agent.Layout.ConfigRoot = configuredRoot
	agent.Files = append(agent.Files, agentapi.AgentFile{Path: "skills/configured/SKILL.md", Content: "configured instructions"})
	if err := s.skills.Save(agent); err != nil {
		t.Fatal(err)
	}
	const prompt = "do the work"
	guest := NewSandboxGuest(s)
	target := sandboxapi.GuestTarget{ID: row.ID, Profile: row.Profile, Solo: row.Purpose == models.SandboxPurposeSolo, ThreadID: row.ThreadID}
	assertPrompt := func(skill, root string) {
		t.Helper()
		got, err := guest.SkillPrompt(target, skill, prompt)
		want := chatcmd.WithSkill(lang.EN, root, skill, prompt)
		if err != nil || got != want {
			t.Fatalf("skill %q: got %q, %v; want %q", skill, got, err, want)
		}
	}
	assertPrompt("configured", configuredRoot)

	home := t.TempDir()
	installed := filepath.Join(home, "skills", "installed")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "SKILL.md"), []byte("installed instructions"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.live[row.ID] = &liveSandbox{home: home, sb: &sandbox.Sandbox{ConfigRoot: residentRoot}}
	assertPrompt("installed", residentRoot)
	if got, err := guest.SkillPrompt(target, "configured", prompt); got != "" || lang.Message(lang.EN, err) != lang.Message(lang.EN, chatcmd.UnknownSkill("configured")) {
		t.Fatalf("uninstalled skill: %q, %v", got, err)
	}

	s.live[row.ID].sb = nil
	assertPrompt("installed", configuredRoot)
}

func TestOpenPreviewGuestDeletesChatWhenConnectionIsCancelled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	operations := make(chan string, 3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/login":
			http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "test-cookie", Path: "/"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/chats":
			operations <- "create"
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"guest-cancelled"}`))
		case r.URL.Path == "/ws":
			operations <- "connect"
			cancel()
			w.WriteHeader(http.StatusServiceUnavailable)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/chats/guest-cancelled":
			operations <- "delete"
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	addr := srv.Listener.Addr().(*net.TCPAddr)
	db := newTestDB(t)
	s := newSandboxService(t, db, &dockerState{})
	row := models.Sandbox{Name: "guest-cancelled", Status: models.SandboxStatusRunning, Host: addr.IP.String(), ACPPort: addr.Port, Token: "bridge-fixture", Profile: "agentA"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	client, closeChat, err := NewSandboxGuest(s).Open(ctx, sandboxapi.GuestTarget{ID: row.ID, Profile: row.Profile})
	if client != nil || closeChat != nil || err == nil {
		t.Fatalf("cancelled open: client=%v cleanup=%t err=%v", client, closeChat != nil, err)
	}
	for _, want := range []string{"create", "connect", "delete"} {
		select {
		case got := <-operations:
			if got != want {
				t.Fatalf("operation %q, want %q", got, want)
			}
		default:
			t.Fatalf("missing %q operation", want)
		}
	}
}

func TestOpenPreviewGuestUsesSeparateBridgeChats(t *testing.T) {
	wireTurns := make(chan []byte, 2)
	bridge, _ := fakeACPServerFramesOnChat(t, func(turn []byte) { wireTurns <- turn }, providerTurnFrames("end_turn", "", "guest reply")...)
	defer bridge.Close()
	target, err := url.Parse(bridge.URL)
	if err != nil {
		t.Fatal(err)
	}
	upstream := httputil.NewSingleHostReverseProxy(target)
	var created atomic.Int32
	connected := make(chan string, 2)
	deleted := make(chan string, 2)
	modelWrites := make(chan string, 2)
	var selected atomic.Value
	selected.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/chats":
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprintf(w, `{"id":"guest-%d"}`, created.Add(1))
		case r.Method == http.MethodGet && r.URL.Path == "/api/models":
			_, _ = fmt.Fprintf(w, `{"configured":true,"models":[{"id":"guest-model"}],"selected":%q,"reasoningEffort":""}`, selected.Load())
		case r.Method == http.MethodPost && r.URL.Path == "/api/model":
			selected.Store("guest-model")
			modelWrites <- r.URL.Query().Get("chat")
			_, _ = w.Write([]byte(`{"selected":"guest-model","resumed":false}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/chats/"):
			deleted <- strings.TrimPrefix(r.URL.Path, "/api/chats/")
		default:
			if r.URL.Path == "/ws" {
				connected <- r.URL.Query().Get("chat")
			}
			upstream.ServeHTTP(w, r)
		}
	}))
	defer srv.Close()
	host, portString, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portString)
	if err != nil {
		t.Fatal(err)
	}
	db := newTestDB(t)
	s := newSandboxService(t, db, &dockerState{})
	row := models.Sandbox{Name: "shared-preview", Status: "running", Host: host, ACPPort: port, Token: "bridge-fixture", Profile: "agentA"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	guest := NewSandboxGuest(s)
	guestTarget := sandboxapi.GuestTarget{ID: row.ID, Profile: row.Profile}
	for _, expected := range []string{"guest-1", "guest-2"} {
		selected.Store("")
		client, closeChat, err := guest.Open(ctx, guestTarget)
		if err != nil {
			t.Fatal(err)
		}
		if changed, err := client.SetIndependentModelSettings(ctx, "unlisted-model", "", nil); changed || err == nil {
			t.Fatalf("unlisted model: changed=%v err=%v", changed, err)
		}
		if changed, err := client.SetIndependentModelSettings(ctx, "guest-model", "", nil); !changed || err != nil {
			t.Fatalf("guest model: changed=%v err=%v", changed, err)
		}
		if got := <-modelWrites; got != expected {
			t.Fatalf("switched %q, want %q", got, expected)
		}
		if execution := guest.Execution(ctx, guestTarget, client.ChatID()); execution.ModelID != "guest-model" || execution.AgentName != "agentA" {
			t.Fatalf("guest execution = %+v", execution)
		}
		file := models.PromptImage{MimeType: "text/plain", Name: "guest.txt", Data: "Z3Vlc3Q="}
		result, err := guest.Chat(ctx, guestTarget, "run-shared", "preview-node", client, "guest prompt", []models.PromptImage{file}, nil)
		closeChat()
		if err != nil || result == nil || result.Narration != "guest reply" {
			t.Fatalf("guest reply: %+v, %v", result, err)
		}
		assertGuestBridgeTurn(t, file, expected, wireTurns, connected, deleted)
	}
	assertGuestBridgeUsage(t, db, row.ID)
}

func assertGuestBridgeTurn(t *testing.T, file models.PromptImage, expected string, wireTurns <-chan []byte, connected, deleted <-chan string) {
	t.Helper()
	var turn struct {
		Images []models.PromptImage `json:"images"`
	}
	if err := json.Unmarshal(<-wireTurns, &turn); err != nil {
		t.Fatal(err)
	}
	if len(turn.Images) != 1 || turn.Images[0].Data != file.Data || turn.Images[0].Name != file.Name || turn.Images[0].MimeType != file.MimeType {
		t.Fatalf("bridge attachments: %+v", turn.Images)
	}
	if got := <-connected; got != expected {
		t.Fatalf("connected to %q, want %q", got, expected)
	}
	if got := <-deleted; got != expected {
		t.Fatalf("deleted %q, want %q", got, expected)
	}
}

func assertGuestBridgeUsage(t *testing.T, db *gorm.DB, sandboxID uint) {
	t.Helper()
	// Visitor turns consume the owner's tokens and are ledgered like the
	// workflow node's own visitor lanes.
	var events []ledgertest.Event
	if err := ledgertest.FindEvents(db.Order("id"), &events); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("guest usage events = %+v", events)
	}
	for _, e := range events {
		if e.Source != models.TokenLedgerSourceWorkflow || e.Phase != models.TokenLedgerPhaseInteractive || e.RunID != "run-shared" || e.NodeID != "preview-node" ||
			e.SandboxID != sandboxID || e.ModelKey != "fixture-model" || e.InputTokens != 7 || e.OutputTokens != 3 {
			t.Fatalf("guest usage event = %+v", e)
		}
	}
}

func TestPreviewGuestUsageFollowsPreviewOwner(t *testing.T) {
	solo := previewGuestUsage(sandboxapi.GuestTarget{ID: 4, Solo: true, ThreadID: "session-1"}, "solo-run", "solo-node")
	if models.TokenLedgerSource(solo.Source) != models.TokenLedgerSourceSolo || models.TokenLedgerPhase(solo.Phase) != models.TokenLedgerPhaseChat || solo.ThreadID != "session-1" || solo.SandboxID != 4 || solo.RunID != "" {
		t.Fatalf("solo preview usage = %+v", solo)
	}
	run := previewGuestUsage(sandboxapi.GuestTarget{ID: 5}, "run-1", "node-1")
	if models.TokenLedgerSource(run.Source) != models.TokenLedgerSourceWorkflow || models.TokenLedgerPhase(run.Phase) != models.TokenLedgerPhaseInteractive || run.RunID != "run-1" || run.NodeID != "node-1" || run.SandboxID != 5 {
		t.Fatalf("workflow preview usage = %+v", run)
	}
}
