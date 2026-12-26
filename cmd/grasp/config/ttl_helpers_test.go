package config

import (
	"testing"
	"time"
)

func TestTTLHelpersAndMergeAcpEnv(t *testing.T) {
	c := &Config{}
	setDefaults(c)
	if c.SandboxCreateTimeout() <= 0 {
		t.Fatalf("default create timeout: %v", c.SandboxCreateTimeout())
	}
	c.Sandbox.CreateTimeoutSeconds = 45
	if c.SandboxCreateTimeout() != 45*time.Second {
		t.Fatalf("create timeout: %v", c.SandboxCreateTimeout())
	}

	c.Sandbox.AcpEnv = map[string]string{"A": "1", "B": "2", "": "skip"}
	c.Sandbox.Env = nil
	c.Sandbox.SetDefaults()
	if c.Sandbox.Env["A"] != "1" || c.Sandbox.Env["B"] != "2" {
		t.Fatalf("mergeAcpEnv: %+v", c.Sandbox.Env)
	}
	t.Setenv("GRASP_SANDBOX_ENV", "C=3, junk, D=4")
	if err := applyEnvOverrides(c); err != nil {
		t.Fatal(err)
	}
	if c.Sandbox.Env["C"] != "3" || c.Sandbox.Env["D"] != "4" {
		t.Fatalf("mergeEnvList: %+v", c.Sandbox.Env)
	}
}
