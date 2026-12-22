package mcp

import "testing"

func TestAsBool(t *testing.T) {
	if !asBool(true) || !asBool("true") || !asBool("1") || asBool("no") || asBool(3) {
		t.Error("asBool wrong")
	}
}
