package httpapi

import (
	"fmt"
	"testing"
	"time"
)

func TestAttemptLimiterScopesAccountToSourceAddress(t *testing.T) {
	var limiter attemptLimiter
	now := time.Now()
	for range attemptsPerAccountPerIP {
		if !limiter.allow("first-peer", "owner", now) {
			t.Fatal("blocked an attempt within the address and account quota")
		}
	}
	for range attemptsPerIP {
		if limiter.allow("first-peer", "owner", now) {
			t.Fatal("accepted an attempt above the address and account quota")
		}
	}
	if !limiter.allow("another-peer", "owner", now) {
		t.Fatal("exhausting the account quota at one address blocked another address")
	}
	for range attemptsPerIP - attemptsPerAccountPerIP {
		if !limiter.allow("first-peer", "another-user", now) {
			t.Fatal("rejected attempts spent the shared address quota")
		}
	}
	if limiter.allow("first-peer", "", now) {
		t.Fatal("accepted a setup attempt above the shared address quota")
	}
	if !limiter.allow("first-peer", "owner", now.Add(attemptWindow)) {
		t.Fatal("expired quotas were retained")
	}
}

func TestAttemptLimiterAdmitsNewClientsAtCapacity(t *testing.T) {
	var limiter attemptLimiter
	now := time.Now()
	for n := range attemptCapacity + 10 {
		if !limiter.allow(fmt.Sprintf("peer-%d", n), fmt.Sprintf("owner-%d", n), now) {
			t.Fatal("full rate-limit tables blocked a new client")
		}
	}
	if len(limiter.byIP.entries) != attemptCapacity || len(limiter.byIPAndAccount.entries) != attemptCapacity {
		t.Fatal("rate-limit tables did not stay bounded")
	}
	if limiter.byIP.entries[attemptKey{ip: "peer-0"}] != nil ||
		limiter.byIPAndAccount.entries[attemptKey{ip: "peer-0", username: "owner-0"}] != nil {
		t.Fatal("the oldest entries were not evicted")
	}
}
