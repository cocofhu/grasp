package agentcatalog_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	"github.com/cocofhu/grasp/plugins/agent/catalog/schema"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
)

func cachedCatalog(t *testing.T, db *gorm.DB, options agentcatalog.Options) *agentcatalog.Service {
	t.Helper()
	if options.ValidateCapabilities == nil {
		options.ValidateCapabilities = grants.Validate
	}
	s, err := agentcatalog.Open(db, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close(t.Context()) })
	return s
}

func profileRedis(t *testing.T) (*miniredis.Miniredis, agentcatalog.Options) {
	t.Helper()
	t.Setenv(crypto.SecretsKeyEnv, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	server := miniredis.RunT(t)
	return server, agentcatalog.Options{RedisURL: "redis://" + server.Addr()}
}

func TestCachedLegacyAgentAcrossServers(t *testing.T) {
	cache, options := profileRedis(t)
	db := databasetest.TemporarySQLite(t)
	writer := cachedCatalog(t, db, agentcatalog.Options{ValidateCapabilities: func(string, *grants.AgentCapabilities) error { return nil }})
	first, peer := cachedCatalog(t, db, options), cachedCatalog(t, db, options)
	const secret = "profile-header-fixture"
	legacy := agentapi.Agent{
		Name: "Assistant", AcpBackend: clicatalog.BackendClaudeCode,
		MCP:          []agentapi.MCPServer{{Name: "remote", URL: "https://example.test/mcp", Headers: map[string]string{"Authorization": secret}}},
		Files:        []agentapi.AgentFile{{Path: "AGENTS.md", Content: "Role"}},
		Capabilities: &grants.AgentCapabilities{Tools: []string{grants.ToolAskForm, grants.ToolShareArtifact, "unknown", grants.ToolSetPreview}},
	}
	if err := writer.Save(legacy); err != nil {
		t.Fatal(err)
	}
	if err := first.Save(legacy); !errors.Is(err, profile.ErrInvalidAgent) {
		t.Fatal("new writes accepted obsolete tools", err)
	}
	check := func(a agentapi.Agent) {
		t.Helper()
		if a.Capabilities == nil || !slices.Equal(a.Capabilities.Tools, []string{grants.ToolAskForm, grants.ToolSetPreview}) {
			t.Fatal("wrong tool projection", a.Capabilities)
		}
		if len(a.Files) != 1 || a.Files[0].Content != "Role" || len(a.MCP) != 1 || a.MCP[0].Headers["Authorization"] != secret {
			t.Fatal("profile files or custom MCP settings changed")
		}
	}
	a, ok := first.Get(legacy.Name)
	if !ok {
		t.Fatal("cache miss failed")
	}
	check(a)
	a.Capabilities.Tools[0] = "changed"
	a.MCP[0].Headers["Authorization"] = "changed"
	key, enc := checkCachedProfile(t, cache, secret)
	// The other node must be able to serve a hit without touching its checkout.
	root := peer.Root()
	file := filepath.Join(root, legacy.Name, "agent.json")
	if err := os.Rename(file, file+".bak"); err != nil {
		t.Fatal(err)
	}
	b, ok, err := peer.Lookup(legacy.Name)
	if !ok || err != nil {
		t.Fatal("cross-node hit failed", err)
	}
	check(b)
	if err := os.Rename(file+".bak", file); err != nil {
		t.Fatal(err)
	}
	all, err := peer.List()
	if err != nil || len(all) != 1 {
		t.Fatal("listing", err)
	}
	check(all[0])
	archive, err := peer.ExportZIP(legacy.Name)
	if err != nil || !bytes.Contains(archive, []byte(grants.ToolShareArtifact)) {
		t.Fatal("ZIP lost the original grants", err)
	}
	cache.FastForward(5 * time.Minute)
	if cache.Exists(key) {
		t.Fatal("cache did not expire")
	}
	c, ok := peer.Get(legacy.Name)
	if !ok || !cache.Exists(key) {
		t.Fatal("expired entry was not refilled")
	}
	check(c)
	// A different server without Redis writes a revocation, then an old
	// in-flight request repopulates the stale entry.
	legacy.Capabilities = &grants.AgentCapabilities{Tools: []string{grants.ToolShareArtifact}}
	if err := writer.Save(legacy); err != nil {
		t.Fatal(err)
	}
	if err := cache.Set(key, enc); err != nil {
		t.Fatal(err)
	}
	if got, ok := first.Get(legacy.Name); !ok || got.Capabilities == nil || len(got.Capabilities.Tools) != 0 {
		t.Fatal("stale cache restored a revoked grant")
	}
	if err := writer.Delete(legacy.Name); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := peer.Lookup(legacy.Name); ok || err != nil {
		t.Fatal("cache resurrected deleted profile", err)
	}
}

func checkCachedProfile(t *testing.T, cache *miniredis.Miniredis, secret string) (string, string) {
	t.Helper()
	keys := cache.Keys()
	if len(keys) != 1 || cache.TTL(keys[0]) != 5*time.Minute {
		t.Fatal("expected one expiring profile", keys)
	}
	key := keys[0]
	enc, err := cache.Get(key)
	if err != nil || strings.Contains(enc, secret) {
		t.Fatal("cache did not store protected bytes", err)
	}
	raw, err := crypto.Decrypt(enc)
	if err != nil || !strings.Contains(raw, grants.ToolShareArtifact) {
		t.Fatal("cache did not retain the original profile", err)
	}
	return key, enc
}

func TestProfileCacheFailureAndAuthority(t *testing.T) {
	cache, options := profileRedis(t)
	db := databasetest.TemporarySQLite(t)
	s := cachedCatalog(t, db, options)
	for _, name := range []string{"editor", "other"} {
		if err := s.Save(agentapi.Agent{Name: name, AcpBackend: clicatalog.BackendCodex, Env: map[string]string{"PROFILE": name}}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name string) {
		t.Helper()
		got, ok, err := s.Lookup(name)
		if err != nil || !ok || got.Env["PROFILE"] != name || got.Capabilities != nil {
			t.Fatal("profile mismatch", name, err)
		}
	}
	check("editor")
	keys := cache.Keys()
	if len(keys) != 1 {
		t.Fatal(keys)
	}
	enc, err := cache.Get(keys[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.Set(strings.TrimSuffix(keys[0], "editor")+"other", enc); err != nil {
		t.Fatal(err)
	}
	check("other")
	if err := cache.Set(keys[0], "corrupt"); err != nil {
		t.Fatal(err)
	}
	check("editor")
	cache.SetError("redis unavailable")
	check("other")
	cache.SetError("")
	if err := db.Migrator().DropTable(&schema.CatalogHead{}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Lookup("editor"); ok || err == nil {
		t.Fatal("served a cached grant without the authoritative head")
	}
}

func TestProfileCacheSkipsLossyOrUnprotectedEntries(t *testing.T) {
	cache, options := profileRedis(t)
	s := cachedCatalog(t, databasetest.TemporarySQLite(t), options)
	for _, body := range []string{"\xff", strings.Repeat("x", 1<<20), "missing key"} {
		if body == "missing key" {
			t.Setenv(crypto.SecretsKeyEnv, "")
		}
		a := agentapi.Agent{Name: "writer", AcpBackend: clicatalog.BackendCodex, Files: []agentapi.AgentFile{{Path: "data", Content: body}}}
		if err := s.Save(a); err != nil {
			t.Fatal(err)
		}
		if got, ok := s.Get(a.Name); !ok || !slices.Equal(got.Files, a.Files) || len(cache.Keys()) != 0 {
			t.Fatal("expected unchanged, uncached workspace", len(body))
		}
	}
}

func TestCachedSkillFilesWithoutLocalCheckout(t *testing.T) {
	db, bucket := newCatalogBucket(t)
	cache, options := profileRedis(t)
	first, second := cachedCatalog(t, db, options), cachedCatalog(t, db, options)
	a := agentapi.Agent{Name: "reviewer", AcpBackend: clicatalog.BackendCodex,
		Files: []agentapi.AgentFile{{Path: "AGENTS.md", Content: "agent"}, {Path: "skills/own/SKILL.md", Content: "own"}, {Path: "skills/own/scripts/run.sh", Content: "echo test"}}}
	if err := first.Save(a); err != nil {
		t.Fatal(err)
	}
	const script = "skills/own/scripts/run.sh"
	if err := os.Chmod(filepath.Join(first.Root(), a.Name, profile.WorkDirName, script), 0700); err != nil {
		t.Fatal(err)
	}
	if _, ok := first.Get(a.Name); !ok || len(cache.Keys()) != 1 {
		t.Fatal("missing cached profile")
	}
	bucket.readErr = errors.New("snapshot unavailable")
	got, ok := second.Get(a.Name)
	if !ok || !slices.Equal(got.Files, a.Files) || !got.ExecutableFiles[script] || len(got.ExecutableFiles) != 1 {
		t.Fatalf("cached files changed %#v", got)
	}
}
