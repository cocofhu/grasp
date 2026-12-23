package installation_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/installation"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/identity/installation/installationtest"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
)

func TestInstallationSeededOnEmptyDB(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "bf.db"))
	if err != nil {
		t.Fatal(err)
	}
	var p installationschema.InstallationProfile
	if err := db.Where("id = ?", installationschema.InstallationID).First(&p).Error; err != nil {
		t.Fatalf("installation missing: %v", err)
	}
	if p.Name != installationschema.DefaultInstallationName {
		t.Fatalf("name = %q", p.Name)
	}
}

func TestNormalizeUnknownModelDisplayName(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", "", false},
		{"  ", "", false},
		{tokens.TokenUsageModelUnknown, "", false},
		{tokens.TokenUsageModelUnknownDisplay, "", false},
		{" gpt-5 ", "gpt-5", false},
		{strings.Repeat("a", 65), "", true},
		{strings.Repeat("中", 64), strings.Repeat("中", 64), false},
		{strings.Repeat("中", 65), "", true},
	}
	for _, tc := range cases {
		got, err := installation.NormalizeUnknownModelDisplayName(tc.in)
		if tc.wantErr {
			if !errors.Is(err, installationapi.ErrUnknownModelDisplayNameTooLong) {
				t.Fatalf("in=%q err=%v", tc.in, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("in=%q got=%q err=%v want=%q", tc.in, got, err, tc.want)
		}
	}
}

func TestInstallationUpdateUnknownModelDisplayName(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "proj_unk.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := installation.New(db)
	if err := installationtest.SeedProfile(db, "UnkAlias", ""); err != nil {
		t.Fatal(err)
	}
	p, err := installation.New(db).Installation()
	if err != nil {
		t.Fatal(err)
	}
	alias := "gpt-5"
	p, err = s.Update(installationapi.InstallationPatch{UnknownModelDisplayName: &alias})
	if err != nil {
		t.Fatal(err)
	}
	if p.UnknownModelDisplayName != "gpt-5" {
		t.Fatalf("alias=%q", p.UnknownModelDisplayName)
	}
	sameAsDefault := tokens.TokenUsageModelUnknownDisplay
	p, err = s.Update(installationapi.InstallationPatch{UnknownModelDisplayName: &sameAsDefault})
	if err != nil {
		t.Fatal(err)
	}
	if p.UnknownModelDisplayName != "" {
		t.Fatalf("new default name should clear, got %q", p.UnknownModelDisplayName)
	}
	bucketKey := tokens.TokenUsageModelUnknown
	p, err = s.Update(installationapi.InstallationPatch{UnknownModelDisplayName: &bucketKey})
	if err != nil {
		t.Fatal(err)
	}
	if p.UnknownModelDisplayName != "" {
		t.Fatalf("default name should clear, got %q", p.UnknownModelDisplayName)
	}
	tooLong := strings.Repeat("x", 65)
	if _, err := s.Update(installationapi.InstallationPatch{UnknownModelDisplayName: &tooLong}); !errors.Is(err, installationapi.ErrUnknownModelDisplayNameTooLong) {
		t.Fatalf("want too-long err, got %v", err)
	}
	blank := "   "
	p, err = s.Update(installationapi.InstallationPatch{UnknownModelDisplayName: &blank})
	if err != nil {
		t.Fatal(err)
	}
	if p.UnknownModelDisplayName != "" {
		t.Fatalf("blank should clear, got %q", p.UnknownModelDisplayName)
	}
}
