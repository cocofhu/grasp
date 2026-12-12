package resident

import (
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
)

func TestWorkflowSSHAuthorizesTheBoundSessionOwner(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	runID := "run-owned-by-alice"
	if err := f.db.Model(&models.SoloSession{}).Where("id = ?", f.id).Update("run_id", runID).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&models.Sandbox{}).Where("id = ?", row.ID).Update("run_id", runID).Error; err != nil {
		t.Fatal(err)
	}
	f.sbx.SetSSHAdminLookup(func(user string) bool { return user == "root-admin" })
	for _, user := range []string{"alice", "root-admin"} {
		if err := f.sbx.AuthorizeSSH(user, row.ID); err != nil {
			t.Fatalf("SSH access for %s: %v", user, err)
		}
	}
	if err := f.sbx.AuthorizeSSH("bob", row.ID); !hasCode(err, apperr.SandboxNotFound) {
		t.Fatalf("another member received SSH access: %v", err)
	}
}
