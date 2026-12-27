package resident

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// Diagnostic projects live outside the UUID namespace of user projects.
const doctorPrefix = "doctor:"

// CreateDoctorSandbox uses the normal admission, input publication and
// authenticated bridge handshake, including reconciliation of lost creates.
func (s *Service) CreateDoctorSandbox(ctx context.Context) (string, error) {
	project := doctorPrefix + uuid.NewString()
	row, err := s.ProjectSandbox(ctx, project, project, nil)
	if err != nil {
		return "", err
	}
	// An allocation outlives the HTTP request. Finish observing it even if
	// the client disconnects so a late success can be removed by its real ID.
	wait, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Minute)
	defer cancel()
	ready := s.WaitReady(wait, row.ID, nil)
	records := sandboxrecords.NewRecords(s.db)
	current, err := records.Get(row.ID)
	if err != nil {
		return "", err
	}
	if current.StartState == sandboxstate.SandboxStartReleased {
		return "", errors.Join(ready, errors.New("diagnostic launch failed"), records.Delete(row.ID))
	}
	if err := errors.Join(ready, ctx.Err()); err != nil {
		if canAttachProject(current) {
			cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer stop()
			err = errors.Join(err, s.Destroy(cleanup, row.ID))
		}
		return "", err
	}
	return current.Name, nil
}

// DestroyDoctorSandbox never accepts the name of a user's project guest.
func (s *Service) DestroyDoctorSandbox(ctx context.Context, name string) error {
	row, err := sandboxrecords.NewRecords(s.db).ByName(name)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if row.ProjectOwner != row.ProjectID || !strings.HasPrefix(row.ProjectID, doctorPrefix) {
		return errors.New("not a diagnostic sandbox")
	}
	return s.Destroy(ctx, row.ID)
}
