package record

import "testing"

func TestMatchesProjectRequiresBothBindingFields(t *testing.T) {
	r := &Resident{ProjectID: "project", ProjectOwner: "owner"}
	if !r.MatchesProject("project", "owner") {
		t.Fatal("valid project binding rejected")
	}
	if r.MatchesProject("sibling", "owner") || r.MatchesProject("project", "other") {
		t.Fatal("partial project binding accepted")
	}
	for _, missing := range []*Resident{nil, {}, {ProjectID: "project"}, {ProjectOwner: "owner"}} {
		if missing.MatchesProject("", "") || missing.MatchesProject("project", "") || missing.MatchesProject("", "owner") {
			t.Fatal("empty project binding accepted")
		}
	}
}
