package main

import "testing"

func TestServerUpgradeCommand(t *testing.T) {
	t.Setenv("CONFIG_PATH", "mounted.yaml")
	for _, test := range []struct {
		args         []string
		action, path string
	}{
		{nil, "", "mounted.yaml"},
		{[]string{"upgrade-online"}, "upgrade-online", "mounted.yaml"},
		{[]string{"upgrade-online", "custom.yaml"}, "upgrade-online", "custom.yaml"},
		{[]string{"upgrade-projects"}, "upgrade-projects", "mounted.yaml"},
		{[]string{"service.yaml"}, "", "service.yaml"},
	} {
		if action, path := serverCommand(test.args); action != test.action || path != test.path {
			t.Errorf("serverCommand(%v) = %q, %q", test.args, action, path)
		}
	}
}
