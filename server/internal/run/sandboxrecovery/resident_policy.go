package sandboxrecovery

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
)

func (r *Reader) SetKeepAlive(id string, on bool) error {
	return r.db.Model(&models.Run{}).Where("id = ?", id).Update("keep_alive", on).Error
}

func (r *Reader) KeepAlive(id string) (int64, error) {
	var count int64
	err := r.db.Model(&models.Run{}).Where("id = ? AND keep_alive = ?", id, true).Count(&count).Error
	return count, err
}

// CaptureRepos reads the repositories frozen on a Run for the capture scope.
func (r *Reader) CaptureRepos(ctx context.Context, id string) ([]models.SessionRepo, error) {
	var row models.Run
	err := r.db.WithContext(ctx).Select("id", "repos").Where("id = ?", id).Take(&row).Error
	return row.Repos, err
}
