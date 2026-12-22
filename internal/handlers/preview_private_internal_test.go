package handlers

import (
	"net/http"
	"testing"
)

func TestStripPrivateReservedHeaders(t *testing.T) {
	h := http.Header{}
	for _, k := range []string{"E2b-Traffic-Access-Token", "X-E2b-Sandbox-Id", "Proxy-Authorization", "Authorization", "X-Api-Key"} {
		h.Set(k, "v")
	}
	stripPrivateReservedHeaders(h)
	if len(h) != 2 || h.Get("Authorization") == "" || h.Get("X-Api-Key") == "" {
		t.Fatalf("headers: %v", h)
	}
}
