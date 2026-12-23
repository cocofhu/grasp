package buildmanifest

import (
	"os"
	"testing"
	"testing/fstest"
)

func TestArchitectureLocalRootsAndOverrides(t *testing.T) {
	repo := fstest.MapFS{
		"architecture.json":               {Data: []byte(`{"modules":{"root":{"dir":"cmd/app"}},"seams":{}}`)},
		"plugins/alpha/architecture.json": {Data: []byte(`{"modules":{"a":{"dir":"records"},"sub":{"dir":"records/work"}},"packages":{".":"root","records/extra":"b"}}`)},
		"plugins/beta/architecture.json":  {Data: []byte(`{"modules":{"b":{"dir":"."}}}`)},
	}
	a, err := ReadArchitecture(repo)
	if err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]string{"plugins/alpha": "root", "plugins/alpha/other": "", "plugins/alpha/records/api": "a", "plugins/alpha/records/work/api": "sub", "plugins/alpha/records/extra": "b", "plugins/alpha/records-old": "", "plugins/beta": "b"} {
		if got := a.PackageOwner(dir); got != want {
			t.Errorf("owner of %s=%s, want %s", dir, got, want)
		}
	}
}

func TestArchitectureRejectsConflictingOwnership(t *testing.T) {
	for _, local := range []string{
		`{"modules":{"root":{"dir":"."}}}`, `{"packages":{"../other":"root"}}`, `{"modules":{"bad":{"dir":"/outside"}}}`,
		`{"packages":{"a":"unknown"}}`, `{"modules":{"Bad-Name":{}}}`,
		`{"modules":{"a":{}}}`, `{"packages":{"files/*.go":"root"}}`,
		`{"modules":{"a":{"dir":"child"}}, "packages":{"child":"root"}}`, `{"layers":[]}`, `{"modules":{"a":{"tables":["Claim"]}}}`, `{}{}`, `{`,
	} {
		repo := fstest.MapFS{"architecture.json": {Data: []byte(`{"modules":{"root":{"dir":"cmd/app"}}}`)}, "plugins/a/architecture.json": {Data: []byte(local)}}
		if _, err := ReadArchitecture(repo); err == nil {
			t.Errorf("accepted %s", local)
		}
	}
}

func TestRepositoryArchitecture(t *testing.T) {
	for _, name := range []string{"modules.json", "modules"} {
		if _, err := os.Stat("../../" + name); err == nil {
			t.Errorf("%s is obsolete", name)
		}
	}
	if _, err := ReadArchitecture(os.DirFS("../..")); err != nil {
		t.Fatal(err)
	}
}
