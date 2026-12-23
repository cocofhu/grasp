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

func TestAssemblyOwnership(t *testing.T) {
	repo := fstest.MapFS{
		"architecture.json": {Data: []byte(`{"modules":{"root":{"layer":"root","dir":"cmd/app"},"other":{"dir":"other"}}}`)},
	}
	for _, tc := range []struct {
		names string
		valid bool
	}{{`"demo"`, true}, {`"unknown"`, false}, {`"other"`, false}, {`"demo","demo"`, false}} {
		repo["plugins/demo/architecture.json"] = &fstest.MapFile{Data: []byte(`{"modules":{"demo":{"dir":"."}},"assembly":[` + tc.names + `]}`)}
		a, err := ReadArchitecture(repo)
		if (err == nil) != tc.valid {
			t.Fatalf("%s: %v", tc.names, err)
		}
		if tc.valid {
			got := a.Modules["root"].Deps
			if len(got) != 1 || got[0] != "demo" || len(a.Modules["other"].Deps) != 0 {
				t.Fatalf("assembly changed unrelated dependencies: %v", a.Modules)
			}
		}
	}
}
