package sandboxtest

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/sandbox/record"
	"gorm.io/gorm"
)

// memoryRecords keeps detached copies of residents and their saved logs.
type memoryRecords struct {
	mu             sync.RWMutex
	nextResidentID uint
	nextArchiveID  uint
	residents      map[uint]record.Resident
	archives       map[string]api.ArchivedLog
}

func newMemoryRecords() *memoryRecords {
	return &memoryRecords{
		residents: make(map[uint]record.Resident),
		archives:  make(map[string]api.ArchivedLog),
	}
}

func (f *memoryRecords) InsertAdmitted(_ context.Context, resident *record.Resident) error {
	f.mu.Lock()
	defer f.mu.Unlock()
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

func (f *memoryRecords) List() ([]record.Resident, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	result := make([]record.Resident, 0, len(f.residents))
	for _, row := range f.residents {
		result = append(result, copyResident(row))
	}
	slices.SortFunc(result, func(left, right record.Resident) int {
		if order := right.CreatedAt.Compare(left.CreatedAt); order != 0 {
			return order
		}
		return cmp.Compare(left.ID, right.ID)
	})
	return result, nil
}

func (f *memoryRecords) RunNode(runID, nodeID string) (record.Resident, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	row, ok := f.latestRunResident(runID, func(row record.Resident) bool { return row.NodeID == nodeID })
	if !ok && runID != "" {
		row, ok = f.latestRunResident(runID, func(row record.Resident) bool { return row.Shared })
	}
	if !ok {
		return record.Resident{}, gorm.ErrRecordNotFound
	}
	return copyResident(row), nil
}

func (f *memoryRecords) latestRunResident(runID string, matches func(record.Resident) bool) (record.Resident, bool) {
	var latest record.Resident
	for _, row := range f.residents {
		if row.Purpose != models.SandboxPurposeRun || row.RunID != runID || !matches(row) {
			continue
		}
		if latest.ID == 0 || row.UpdatedAt.After(latest.UpdatedAt) ||
			(row.UpdatedAt.Equal(latest.UpdatedAt) && row.ID < latest.ID) {
			latest = row
		}
	}
	return latest, latest.ID != 0
}

func (f *memoryRecords) Delete(id uint) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.residents, id)
	return nil
}

func (f *memoryRecords) UpdatePulling(id uint) error {
	f.changeStatus(id, models.SandboxStatusPulling, models.SandboxStatusCreating, models.SandboxStatusPulling)
	return nil
}

func (f *memoryRecords) UpdateCreating(id uint) error {
	f.changeStatus(id, models.SandboxStatusCreating, models.SandboxStatusPulling)
	return nil
}

func (f *memoryRecords) CompleteStart(id uint, name, home string, endpoint api.ResidentEndpoint, modelFingerprint, gitFingerprint string, at time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.residents[id]
	if !ok {
		return false, nil
	}
	if conflict, exists := f.byName(name); exists && conflict.ID != id {
		return false, errors.New("sandbox name already exists")
	}
	row.Name = name
	row.HomeDir = home
	row.Host = endpoint.Host
	row.ACPPort = endpoint.ACPPort
	row.CodeServerPort = endpoint.CodeServerPort
	row.ModelBindingFingerprint = modelFingerprint
	row.GitBindingsFingerprint = gitFingerprint
	row.Status = models.SandboxStatusRunning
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
		if row.Status != models.SandboxStatusStopped {
			used++
		}
	}
	return used, nil
}

func (f *memoryRecords) ReserveRecovery(id uint) error {
	if !f.changeStatus(id, models.SandboxStatusResuming, models.SandboxStatusStopped) {
		return errors.New("sandbox changed while reserving recovery capacity")
	}
	return nil
}

func (f *memoryRecords) ReleaseRecovery(id uint) error {
	f.changeStatus(id, models.SandboxStatusStopped, models.SandboxStatusResuming)
	return nil
}

func (f *memoryRecords) BeginRemoval(id uint) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if row, ok := f.residents[id]; ok {
		row.Status = models.SandboxStatusDeleting
		row.CleanupPending = true
		row.UpdatedAt = time.Now()
		f.residents[id] = row
	}
	return nil
}

func (f *memoryRecords) MarkReleased(id uint) error {
	f.changeStatus(id, models.SandboxStatusStopped)
	return nil
}

func (f *memoryRecords) changeStatus(id uint, to models.SandboxStatus, from ...models.SandboxStatus) bool {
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
