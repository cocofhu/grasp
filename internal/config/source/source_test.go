package source

import (
	"testing"
	"time"
)

func TestStrictConfigurationSource(t *testing.T) {
	var option struct {
		Limit int `yaml:"limit"`
	}
	for _, bad := range []string{"limit: 1\n---\nlimit: 2", "other: 2", "limit: 1\nlimit: 2", "limit: no"} {
		if err := Decode([]byte(bad), &option); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if err := Decode([]byte("limit: 2"), &option); err != nil || option.Limit != 2 {
		t.Fatalf("valid input: %v %v", option, err)
	}
	if err := Decode(nil, &option); err != nil || option.Limit != 2 {
		t.Fatalf("empty input: %v %v", option, err)
	}
}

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
