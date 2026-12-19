package models

import "testing"

func TestModelBucketsDistinguishMissingAndEmptyReports(t *testing.T) {
	t.Parallel()
	if CloneTokenUsageByModel(nil) != nil || AddTokenUsageByModel(nil, nil) != nil {
		t.Fatal("missing detail must remain nil")
	}
	if got := AddTokenUsageByModel(nil, TokenUsageByModel{}); got == nil || len(got) != 0 {
		t.Fatalf("empty detail lost: %#v", got)
	}
	report := TokenUsageByModel{"a": {InputTokens: 10, OutputTokens: 2, CacheReadTokens: 3, CacheWriteTokens: 4, Source: TokenUsageSourceUpstream}}
	got := AddTokenUsageByModel(nil, report)
	got = AddTokenUsageByModel(got, TokenUsageByModel{
		"a": {InputTokens: 1, OutputTokens: 2, CacheReadTokens: 3, CacheWriteTokens: 4},
		"b": {OutputTokens: 5},
	})
	want := TokenUsage{InputTokens: 11, OutputTokens: 4, CacheReadTokens: 6, CacheWriteTokens: 8}
	if got["a"].AsTokenUsage() != want || got["a"].Total() != 29 || got["b"].Total() != 5 {
		t.Fatalf("usage: %+v", got)
	}
	if report["a"].Total() != 19 || len(report) != 1 {
		t.Fatalf("input mutated: %+v", report)
	}
	if len(AddTokenUsageByModel(got, nil)) != 2 {
		t.Fatal("missing report erased previous buckets")
	}
}

func TestModelBucketAttributionIsOrderIndependent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		first, second ModelTokenUsageSource
		filled        bool
		want          ModelTokenUsageSource
	}{
		{TokenUsageSourceUnknown, TokenUsageSourceUpstream, false, TokenUsageSourceUpstream},
		{TokenUsageSourceUnknown, TokenUsageSourceUnset, false, TokenUsageSourceUnknown},
		{TokenUsageSourceBridge, TokenUsageSourceUpstream, false, TokenUsageSourceBridge},
		{TokenUsageSourceUpstream, TokenUsageSourceUnset, false, TokenUsageSourceUpstream},
		{TokenUsageSourceBridge, TokenUsageSourceUnknown, true, TokenUsageSourceBridge},
	} {
		a := ModelTokenUsage{Source: tc.first, Filled: tc.filled}
		b := ModelTokenUsage{Source: tc.second}
		for _, pair := range [][2]ModelTokenUsage{{a, b}, {b, a}} {
			got := AddTokenUsageByModel(TokenUsageByModel{"m": pair[0]}, TokenUsageByModel{"m": pair[1]})["m"]
			if got.Source != tc.want || got.Filled != tc.filled {
				t.Errorf("merging %+v got %+v, want %q (filled %v)", pair, got, tc.want, tc.filled)
			}
		}
	}
}
