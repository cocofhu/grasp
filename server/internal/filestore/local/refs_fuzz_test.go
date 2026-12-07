package filestore

import (
	"strings"
	"testing"
)

const fuzzArchiveID = "06727a11-66cc-4ecd-b29b-d08add99c940"

func FuzzParseFileRef(f *testing.F) {
	digest := strings.Repeat("ab", 32)
	f.Add("")
	f.Add(Prefix + Text + "/" + digest)
	f.Add(Prefix + workspaceArchiveNamespace + "/" + fuzzArchiveID + "/" + JSON + "/" + digest)
	f.Add(Prefix + Image + "/unknown")
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 4096 {
			t.Skip()
		}
		if _, _, err := Parse(input); err == nil && !IsRef(input) {
			t.Fatal("Parse accepted a reference that IsRef rejected")
		}
	})
}

func FuzzValidArchiveID(f *testing.F) {
	f.Add("")
	f.Add(fuzzArchiveID)
	f.Add(strings.ToUpper(fuzzArchiveID))
	f.Add("archive")
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 4096 {
			t.Skip()
		}
		if validArchiveID(input) && (strings.ContainsAny(input, "/\\") || strings.Contains(input, "..")) {
			t.Fatal("a valid archive ID contains a path delimiter")
		}
	})
}
