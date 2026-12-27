package link

import (
	"strings"
	"testing"
)

func TestTurnLossBindsOriginalObservation(t *testing.T) {
	key := []byte("fixture")
	const uri = TurnObservePath + "?chat=chat&operation=op&epoch=5&after=2&final=1"
	const old = "boot.one"
	for _, tc := range []struct{ boot, current, reason string }{
		{"boot", "", "worker exited"}, {"boot", "boot.two", "worker replaced"}, {"new", "", "runner restarted"},
		{"new", "new.two", "runner restarted"}, {"boot", old, ""}, {"new", "boot.other", ""}, {"", "", ""},
	} {
		proof := TurnLossProof(key, uri, old, tc.boot, tc.current)
		if reason, ok := VerifyTurnLoss(key, uri, old, proof); ok != (tc.reason != "") || reason != tc.reason {
			t.Fatalf("slot %+v: %q %v", tc, reason, ok)
		}
		for _, part := range []string{"chat=chat", "operation=op", "epoch=5", "after=2", "&final=1"} {
			if _, ok := VerifyTurnLoss(key, strings.Replace(uri, part, "", 1), old, proof); ok {
				t.Fatalf("accepted changed %s", part)
			}
		}
		if _, ok := VerifyTurnLoss(key, uri, "boot.other", proof); ok {
			t.Fatal("accepted another worker")
		}
		if _, ok := VerifyTurnLoss([]byte("another"), uri, old, proof); ok {
			t.Fatal("accepted another allocation")
		}
	}
}
