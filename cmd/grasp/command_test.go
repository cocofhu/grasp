package main

import "testing"

func TestServerCommandPaths(t *testing.T) {
	t.Setenv("CONFIG_PATH", "mounted.yaml")
	for _, test := range []struct {
		args         []string
		action, path string
	}{
		{nil, "", "mounted.yaml"},
		{[]string{"setup-code", "custom.yaml"}, "setup-code", "custom.yaml"},
		{[]string{"rotate-secrets"}, "rotate-secrets", "mounted.yaml"},
		{[]string{"service.yaml"}, "", "service.yaml"},
	} {
		if action, path := serverCommand(test.args); action != test.action || path != test.path {
			t.Errorf("serverCommand(%v) = %q, %q", test.args, action, path)
		}
	}
}
