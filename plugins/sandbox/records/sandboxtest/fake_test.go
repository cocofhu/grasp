package sandboxtest

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// memoryRecords keeps detached copies of residents and their saved logs.
type memoryRecords struct {
	mu             sync.RWMutex
	nextResidentID uint
	residents      map[uint]record.Resident
	archives       map[string]string
}

func newMemoryRecords() *memoryRecords {
	return &memoryRecords{
		residents: make(map[uint]record.Resident),
		archives:  make(map[string]string),
	}
}

func (f *memoryRecords) InsertAdmitted(_ context.Context, resident *record.Resident) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !resident.HasProject() {
		return errors.New("sandbox requires a project and its owner")
	}
	for _, other := range f.residents {
		if other.ProjectID == resident.ProjectID {
			return errors.New("project already has a sandbox")
		}
	}
	if _, exists := f.byName(resident.Name); exists {
		return errors.New("sandbox name already exists")
	}
	if _, exists := f.residents[resident.ID]; exists {
		return errors.New("sandbox ID already exists")
	}
	if resident.ID == 0 {
		resident.ID = f.nextResidentID + 1
	}
	f.nextResidentID = max(f.nextResidentID, resident.ID)
	now := time.Now()
	if resident.CreatedAt.IsZero() {
		resident.CreatedAt = now
	}
	if resident.UpdatedAt.IsZero() {
		resident.UpdatedAt = now
	}
	saved := copyResident(*resident)
	saved.DestroyAt = nil
	f.residents[saved.ID] = saved
	return nil
}

func (f *memoryRecords) Get(id uint) (*record.Resident, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	row, ok := f.residents[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	result := copyResident(row)
	return &result, nil
}

func (f *memoryRecords) ByName(name string) (*record.Resident, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	row, ok := f.byName(name)
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	result := copyResident(row)
	return &result, nil
}

func (f *memoryRecords) byName(name string) (record.Resident, bool) {
	for _, row := range f.residents {
		if row.Name == name {
			return row, true
		}
	}
	return record.Resident{}, false
}

func (f *memoryRecords) ListOwned(_ context.Context, owner string) ([]record.Resident, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	result := make([]record.Resident, 0, len(f.residents))
	for _, row := range f.residents {
		if row.OwnedBy(owner) {
			result = append(result, copyResident(row))
		}
	}
	slices.SortFunc(result, func(left, right record.Resident) int {
		if order := right.CreatedAt.Compare(left.CreatedAt); order != 0 {
			return order
		}
		return cmp.Compare(left.ID, right.ID)
	})
	return result, nil
}

func (f *memoryRecords) Delete(id uint) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.residents, id)
	return nil
}

func (f *memoryRecords) UpdatePulling(id uint) error {
	f.changeStatus(id, sandboxstate.SandboxStatusPulling, sandboxstate.SandboxStatusCreating, sandboxstate.SandboxStatusPulling)
	return nil
}

func (f *memoryRecords) UpdateCreating(id uint) error {
	f.changeStatus(id, sandboxstate.SandboxStatusCreating, sandboxstate.SandboxStatusPulling)
	return nil
}

func (f *memoryRecords) CompleteStart(id uint, reservation, name string, services api.ResidentServices, gitFingerprint string, at time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.residents[id]
	if !ok || row.Name != reservation || row.CleanupPending || (row.Status != sandboxstate.SandboxStatusCreating && row.Status != sandboxstate.SandboxStatusPulling && !(row.Status == sandboxstate.SandboxStatusError && row.StartState == sandboxstate.SandboxStartChecking)) {
		return false, nil
	}
	if conflict, exists := f.byName(name); exists && conflict.ID != id {
		return false, errors.New("sandbox name already exists")
	}
	row.Name = name
	row.StartState = sandboxstate.SandboxStartNormal
	row.SupportsACP = services.ACP
	row.SupportsIDE = services.IDE
	row.GitBindingsFingerprint = gitFingerprint
	row.Status = sandboxstate.SandboxStatusRunning
	row.Error = ""
	row.LastActiveAt = &at
	row.ModelActiveAt = &at
	row.UpdatedAt = at
	f.residents[id] = row
	return true, nil
}

func (f *memoryRecords) Occupied() (int64, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	var used int64
	for _, row := range f.residents {
		if row.Status != sandboxstate.SandboxStatusStopped && row.StartState != sandboxstate.SandboxStartReleased {
			used++
		}
	}
	return used, nil
}

// Reservation writes affect only resident status and timestamps. Publish the
// tentative rows together on commit and discard them on rollback.
func (f *memoryRecords) transaction(ctx context.Context, apply func(context.Context, reservation) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	tx := &memoryRecords{residents: maps.Clone(f.residents)}
	if err := apply(ctx, tx); err != nil {
		return err
	}
	f.residents = tx.residents
	return nil
}

func (f *memoryRecords) ReservationStatus(_ context.Context, id uint, owner string) (sandboxstate.SandboxStatus, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	row, err := f.ownedRecovery(id, owner)
	return row.Status, err
}

func (f *memoryRecords) ownedRecovery(id uint, owner string) (record.Resident, error) {
	row, ok := f.residents[id]
	if !ok {
		return row, gorm.ErrRecordNotFound
	}
	if !row.WorkspaceLeases.Releasing(time.Now()) || row.WorkspaceLeases.Writer != owner {
		return row, errors.New("sandbox workspace lease expired")
	}
	return row, nil
}

func (f *memoryRecords) ReserveRecoveryInTransaction(_ context.Context, id uint) error {
	if !f.changeStatus(id, sandboxstate.SandboxStatusResuming, sandboxstate.SandboxStatusStopped) {
		return errors.New("sandbox changed while reserving recovery capacity")
	}
	return nil
}

func (f *memoryRecords) ReleaseOwnedRecovery(id uint, owner string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, err := f.ownedRecovery(id, owner)
	if err == nil && row.Status == sandboxstate.SandboxStatusResuming {
		row.Status = sandboxstate.SandboxStatusStopped
		f.residents[id] = row
	}
	return err
}

func (f *memoryRecords) BeginRemoval(id uint) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if row, ok := f.residents[id]; ok {
		row.Status = sandboxstate.SandboxStatusDeleting
		row.CleanupPending = true
		row.UpdatedAt = time.Now()
		f.residents[id] = row
	}
	return nil
}

func (f *memoryRecords) MarkReleased(id uint) error {
	f.changeStatus(id, sandboxstate.SandboxStatusStopped)
	return nil
}

func (f *memoryRecords) changeStatus(id uint, to sandboxstate.SandboxStatus, from ...sandboxstate.SandboxStatus) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.residents[id]
	if !ok || (len(from) > 0 && !slices.Contains(from, row.Status)) {
		return false
	}
	row.Status = to
	row.UpdatedAt = time.Now()
	f.residents[id] = row
	return true
}

func copyResident(row record.Resident) record.Resident {
	row.Repos = slices.Clone(row.Repos)
	row.RecoveryPoints = slices.Clone(row.RecoveryPoints)
	if row.LastActiveAt != nil {
		row.LastActiveAt = new(*row.LastActiveAt)
	}
	if row.ModelActiveAt != nil {
		row.ModelActiveAt = new(*row.ModelActiveAt)
	}
	return row
}
