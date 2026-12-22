package sandboxtest

import (
	"gorm.io/gorm"
)

func (f *memoryRecords) SaveArchive(name, content string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.archives[name] = content
	return nil
}

func (f *memoryRecords) ReadArchive(name string) (string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if log, ok := f.archives[name]; ok {
		return log, nil
	}
	return "", gorm.ErrRecordNotFound
}
