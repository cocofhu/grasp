package resident

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// Diagnostic projects live outside the UUID namespace of user projects.
const doctorPrefix = "doctor:"

// CreateDoctorSandbox uses the normal admission, input publication and
// authenticated bridge handshake, including reconciliation of lost creates.
func (s *Service) CreateDoctorSandbox(ctx context.Context) (string, error) {
	return s.createDoctorSandbox(ctx, 3*time.Minute)
}

func (s *Service) createDoctorSandbox(ctx context.Context, timeout time.Duration) (string, error) {
	project := doctorPrefix + uuid.NewString()
	row, err := s.allocateResident(ctx, project, project, nil, "")
	if err != nil {
		return "", err
	}
	wait, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	name, err := s.waitDoctorStart(wait, row)
	if err == nil && ctx.Err() == nil {
		return name, nil
	}
	done, cleanupErr := s.releaseDoctorStart(context.Background(), row)
	if !done {
		go s.watchDoctorStart(row)
	}
	return "", errors.Join(err, ctx.Err(), cleanupErr)
}

func (s *Service) waitDoctorStart(ctx context.Context, start *sandboxrecord.Resident) (string, error) {
	if err := s.WaitReady(ctx, start.ID, nil); err != nil {
		return "", err
	}
	current, err := sandboxrecords.NewRecords(s.db).GetOwned(ctx, start.ID, start.ProjectOwner)
	if err != nil {
		return "", err
	}
	if !sameDoctorStart(start, current) || !canAttachProject(current) {
		return "", errors.New("diagnostic launch failed")
	}
	return current.Name, nil
}

func isDoctorProject(row *sandboxrecord.Resident) bool {
	return row.ProjectOwner == row.ProjectID && strings.HasPrefix(row.ProjectID, doctorPrefix)
}

// The reservation name changes to a Gateway ID on adoption. A retry can
// reuse the resident ID, but rotates the allocation token.
func sameDoctorStart(start, current *sandboxrecord.Resident) bool {
	return isDoctorProject(start) && current.MatchesProject(start.ProjectID, start.ProjectOwner) &&
		current.ID == start.ID && start.Token != "" && current.Token == start.Token
}

// Leave the reservation and its quota with the allocator until it or the
// reconciler confirms a guest or acknowledges release.
func (s *Service) releaseDoctorStart(ctx context.Context, start *sandboxrecord.Resident) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	records := sandboxrecords.NewRecords(s.db)
	current, err := records.GetOwned(ctx, start.ID, start.ProjectOwner)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if !sameDoctorStart(start, current) || current.CleanupPending {
		return true, nil
	}
	switch {
	case current.StartState == sandboxstate.SandboxStartReleased:
		err = records.DeleteReleasedStart(ctx, current)
	case canAttachProject(current):
		err = s.Destroy(ctx, current.ID)
	default:
		return false, nil
	}
	return err == nil, err
}

// Only an unclaimed diagnostic needs an observer. Follow that one row even
// when another controller settles a lost create response.
func (s *Service) watchDoctorStart(start *sandboxrecord.Resident) {
	ctx, cancel := context.WithTimeout(context.Background(), projectStartTimeout)
	defer cancel()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var lastErr error
	for {
		select {
		case <-ctx.Done():
			log.Warn().Err(lastErr).Uint("sandbox", start.ID).Msg("diagnostic allocation still unresolved")
			return
		case <-ticker.C:
			done, err := s.releaseDoctorStart(ctx, start)
			if done {
				return
			}
			lastErr = err
		}
	}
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
	if !isDoctorProject(row) || row.StartState != sandboxstate.SandboxStartNormal {
		return errors.New("not a diagnostic sandbox")
	}
	return s.Destroy(ctx, row.ID)
}
