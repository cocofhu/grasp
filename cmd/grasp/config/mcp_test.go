package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunnerListener(t *testing.T) {
	path := filepath.Join(t.TempDir(), "grasp.yaml")
	if err := os.WriteFile(path, []byte("server:\n  port: 8123\n  mcp_listen: '127.0.0.1:9001'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRASP_MCP_LISTEN", "")
	t.Setenv("GRASP_MCP_ADVERTISE", "")
	cfg, err := parse(path)
	if err != nil || cfg.Server.MCPListen != "127.0.0.1:9001" || cfg.Server.MCPAdvertise != "http://host.docker.internal:9001" {
		t.Fatalf("independent Runner defaults: %v", err)
	}
	t.Setenv("GRASP_MCP_LISTEN", "[::1]:9011")
	t.Setenv("GRASP_MCP_ADVERTISE", "https://tools.example.org/")
	cfg, err = parse(path)
	if err != nil || cfg.Server.MCPListen != "[::1]:9011" || cfg.Server.MCPAdvertise != "https://tools.example.org/" {
		t.Fatalf("environment overrides: %v", err)
	}
	for _, addr := range []string{":8123", "localhost", "https://host:9090", ":0", ":65536", ":invalid"} {
		t.Setenv("GRASP_MCP_LISTEN", addr)
		if _, err := parse(path); err == nil {
			t.Errorf("accepted listen %q", addr)
		}
	}
	t.Setenv("GRASP_MCP_LISTEN", ":9002")
	t.Setenv("GRASP_PUBLIC_ADVERTISE", "https://www.example.org")
	for _, origin := range []string{
		"ws://host", "https://:443", "http://host:0", "http://host:65536", "http://host:", "http://host/mcp",
		"http://host#secret", "http://host?", "http://host?token=secret", "http://user:secret@host",
		"http://one,https://two", "https://WWW.example.org:443/", "http://host.docker.internal:8123", "http://grasp:8123", "https://www.example.org.",
	} {
		t.Setenv("GRASP_MCP_ADVERTISE", origin)
		if _, err := parse(path); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("accepted or disclosed invalid origin %q", origin)
		}
	}
}

func TestRunnerReloadKeepsBoundPort(t *testing.T) {
	prev := GetConfig()
	t.Cleanup(func() { StoreConfig(prev) })
	path := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("GRASP_MCP_LISTEN", ":8901")
	t.Setenv("GRASP_MCP_ADVERTISE", "")
	if err := Load(path); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRASP_MCP_LISTEN", ":8902")
	if _, err := Reload(path); err == nil || EffectiveMCPAdvertise() != "http://host.docker.internal:8901" {
		t.Fatal("reload advertised an unbound listener")
	}
	t.Setenv("GRASP_MCP_LISTEN", ":8901")
	t.Setenv("GRASP_MCP_ADVERTISE", "https://tools.example.org")
	if _, err := Reload(path); err != nil || EffectiveMCPAdvertise() != "https://tools.example.org" {
		t.Fatalf("reload dedicated proxy: %v", err)
	}
}
