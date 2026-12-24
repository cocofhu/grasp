package config

import (
	"testing"
	"time"
)

func TestConfigurationValues(t *testing.T) {
	env := Env(func(k string) string { return k })
	if env.Int("bad") != 0 || env.Int("") != 0 || env.Int("-3") != -3 {
		t.Fatal("optional integer")
	}
	for input, want := range map[string]time.Duration{" 3d ": 72 * time.Hour, "bad": time.Second, "": time.Second, "15m": 15 * time.Minute, "0d": time.Second} {
		if v := Duration(input, time.Second); v != want {
			t.Errorf("%q = %s, want %s", input, v, want)
		}
	}
}
