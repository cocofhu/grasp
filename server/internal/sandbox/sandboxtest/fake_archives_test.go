package sandboxtest

import (
	"cmp"
	"slices"
	"time"

	"github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/sandbox/record"
	"gorm.io/gorm"
)

func (f *memoryRecords) SaveArchive(name, content string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	log, ok := f.archives[name]
	if !ok {
		f.nextArchiveID++
		log = api.ArchivedLog{ID: f.nextArchiveID, Name: name, CreatedAt: now}
	}
	resident, _ := f.byName(name)
	log.RunID = resident.RunID
	log.NodeID = resident.NodeID
	log.Profile = resident.Profile
	log.Content = content
	log.UpdatedAt = now
	f.archives[name] = log
	return nil
}

func (f *memoryRecords) ReadArchive(name string) (string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if log, ok := f.archives[name]; ok {
		return log.Content, nil
	}
	return "", gorm.ErrRecordNotFound
}

func (f *memoryRecords) ReadNodeArchive(runID, nodeID string, resident record.Resident) (string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	var latest api.ArchivedLog
	for _, log := range f.archives {
		if log.RunID != runID || (nodeID != "" && log.NodeID != nodeID) {
			continue
		}
		if latest.ID == 0 || log.UpdatedAt.After(latest.UpdatedAt) ||
			(log.UpdatedAt.Equal(latest.UpdatedAt) && log.ID < latest.ID) {
			latest = log
		}
	}
	if latest.ID != 0 {
		return latest.Content, nil
	}
	if resident.Shared && resident.Name != "" {
		if log, ok := f.archives[resident.Name]; ok {
			return log.Content, nil
		}
	}
	return "", gorm.ErrRecordNotFound
}

func (f *memoryRecords) RunArchives(runID string) []api.ArchivedLog {
	f.mu.RLock()
	defer f.mu.RUnlock()
	logs := make([]api.ArchivedLog, 0)
	for _, log := range f.archives {
		if log.RunID == runID {
			logs = append(logs, log)
		}
	}
	slices.SortFunc(logs, func(left, right api.ArchivedLog) int {
		if order := cmp.Compare(left.NodeID, right.NodeID); order != 0 {
			return order
		}
		if order := left.UpdatedAt.Compare(right.UpdatedAt); order != 0 {
			return order
		}
		return cmp.Compare(left.ID, right.ID)
	})
	return logs
}
