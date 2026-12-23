package config

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/config/source"
)

func TestDecodePlugin(t *testing.T) {
	var cfg Config
	err := source.Decode([]byte("plugins:\n  a: {limit: 3}\n  b: {unknown: 5}\n  c: [1]\n  d: {limit: bad}\n  e: {limit: 2, limit: 3}\n"), &cfg)
	if err != nil {
		t.Fatal(err)
	}
	type options struct {
		Limit int `yaml:"limit"`
	}
	dst := options{Limit: 7}
	if err := cfg.DecodePlugin("absent", &dst); err != nil || dst.Limit != 7 {
		t.Fatalf("default: %v, %v", dst, err)
	}
	if err := cfg.DecodePlugin("a", &dst); err != nil || dst.Limit != 3 {
		t.Fatalf("override: %v, %v", dst, err)
	}
	for _, name := range []string{"b", "c", "d", "e"} {
		if err := cfg.DecodePlugin(name, &options{}); err == nil || !strings.Contains(err.Error(), "plugins."+name) {
			t.Errorf("plugin %s: %v", name, err)
		}
	}
	if err := source.Decode([]byte("plugnis: {}\n"), &cfg); err == nil {
		t.Fatal("accepted misspelled root key")
	}
}
