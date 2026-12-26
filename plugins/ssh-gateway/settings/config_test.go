package settings

import (
	"testing"

	"gopkg.in/yaml.v3"
)

func TestSSHGatewayEnvAndDefaults(t *testing.T) {
	missing := func(any) error { return nil }
	c, err := Load(missing)
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Listen: ":2222", PublicPort: 2222,
		MaxConns: 200, MaxConnsPerSandbox: 10,
	}
	if c != want {
		t.Fatalf("defaults = %+v", c)
	}

	t.Setenv("GRASP_SSH_GATEWAY_ENABLED", "true")
	t.Setenv("GRASP_SSH_GATEWAY_LISTEN", "0.0.0.0:2200")
	t.Setenv("GRASP_SSH_GATEWAY_PUBLIC_HOST", "ssh.grasp.example.com")
	t.Setenv("GRASP_SSH_GATEWAY_HOST_KEY_PATH", "/data/host_key")
	t.Setenv("GRASP_SSH_GATEWAY_MAX_CONNS", "50")
	t.Setenv("GRASP_SSH_GATEWAY_MAX_CONNS_PER_SANDBOX", "4")
	t.Setenv("GRASP_SSH_GATEWAY_ADMINS_ONLY", "true")
	c, err = Load(missing)
	if err != nil {
		t.Fatal(err)
	}
	want = Config{
		Enabled: true, Listen: "0.0.0.0:2200", PublicHost: "ssh.grasp.example.com", PublicPort: 2200,
		HostKeyPath: "/data/host_key", MaxConns: 50, MaxConnsPerSandbox: 4, AdminsOnly: true,
	}
	if c != want {
		t.Fatalf("env = %+v", c)
	}

	t.Setenv("GRASP_SSH_GATEWAY_PUBLIC_PORT", "443")
	if c, err = Load(missing); err != nil || c.PublicPort != 443 {
		t.Fatalf("public port override = %+v %v", c, err)
	}

	t.Setenv("GRASP_SSH_GATEWAY_LISTEN", "2222")
	if _, err := Load(missing); err == nil {
		t.Fatal("listen without a port separator must fail startup")
	}
}

func TestValidateSSHGateway(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  Config
		ok   bool
	}{
		{"disabled ignores fields", Config{Listen: "bad"}, true},
		{"ok", Config{Enabled: true, Listen: ":2222", PublicPort: 2222, PublicHost: "ssh.example.com"}, true},
		{"bad listen", Config{Enabled: true, Listen: "localhost"}, false},
		{"zero port", Config{Enabled: true, Listen: ":0"}, false},
		{"bad public port", Config{Enabled: true, Listen: ":2222", PublicPort: 70000}, false},
		{"host with scheme", Config{Enabled: true, Listen: ":2222", PublicHost: "ssh://x"}, false},
	} {
		if err := tc.cfg.Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: err = %v", tc.name, err)
		}
	}
}

func TestSSHGatewayEmptyEnvKeepsYAML(t *testing.T) {
	decode := func(target any) error {
		return yaml.Unmarshal([]byte("enabled: true\nadmins_only: true\nlisten: ':2200'\n"), target)
	}
	for _, key := range []string{"GRASP_SSH_GATEWAY_ENABLED", "GRASP_SSH_GATEWAY_ADMINS_ONLY", "GRASP_SSH_GATEWAY_LISTEN", "GRASP_SSH_GATEWAY_PUBLIC_PORT", "GRASP_SSH_GATEWAY_MAX_CONNS"} {
		t.Setenv(key, "") // what Compose passes for an unset ${VAR:-}
	}
	c, err := Load(decode)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Enabled || !c.AdminsOnly || c.Listen != ":2200" || c.PublicPort != 2200 {
		t.Fatalf("empty env overrode YAML: %+v", c)
	}
}
