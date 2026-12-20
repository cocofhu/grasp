package config

import "testing"

func TestConfigZero(t *testing.T) {
	var c Config
	if c.GinMode != "" || c.Model != "" {
		t.Fatal("zero values")
	}
	c = Config{GinMode: "release", Model: "auto"}
	if c.GinMode != "release" || c.Model != "auto" {
		t.Fatal(c)
	}
}
