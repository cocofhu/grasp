package auth

import (
	"fmt"
	"testing"
	"time"
)

func TestAttemptLimiterBoundsBothAddressAndAccount(t *testing.T) {
	var limiter attemptLimiter
	now := time.Now()
	for range attemptsPerIP {
		if !limiter.allow("first-peer", "owner", now) {
			t.Fatal("blocked an attempt within the address quota")
		}
	}
	if limiter.allow("first-peer", "different-account", now) {
		t.Fatal("address quota reset for a different account")
	}
	for n := attemptsPerIP; n < attemptsPerUser; n++ {
		if !limiter.allow(fmt.Sprintf("peer-%d", n), "owner", now) {
			t.Fatal("blocked an attempt within the account quota")
		}
	}
	if limiter.allow("another-peer", "owner", now) {
		t.Fatal("account quota reset for a different address")
	}
	if !limiter.allow("another-peer", "owner", now.Add(attemptWindow)) {
		t.Fatal("expired account quota was retained")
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
	if len(limiter.ip.entries) != attemptCapacity || len(limiter.account.entries) != attemptCapacity {
		t.Fatal("rate-limit tables did not stay bounded")
	}
	if limiter.ip.entries["peer-0"] != nil || limiter.account.entries["owner-0"] != nil {
		t.Fatal("the oldest entries were not evicted")
	}
}
