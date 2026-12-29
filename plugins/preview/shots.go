package preview

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
	"github.com/cocofhu/grasp/plugins/preview/internal/address"
	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

var errShot = errors.New("preview screenshot unavailable")
var shotSizes = [...]int{640, 1280, 2560}

func (s *Service) AutoShots(ctx context.Context, project string) (bool, error) {
	var policy previewschema.PreviewPolicy
	err := s.db.WithContext(ctx).Where("project_id = ?", project).Limit(1).Find(&policy).Error
	return !policy.Disabled, err
}

func (s *Service) SetAutoShots(ctx context.Context, project string, enabled bool) error {
	err := s.db.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).Create(&previewschema.PreviewPolicy{ProjectID: project, Disabled: !enabled}).Error
	if err != nil || enabled {
		return err
	}
	var rows []previewschema.PreviewShot
	if err := s.db.WithContext(ctx).Where("project_id = ?", project).Find(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		if err := s.clear(ctx, r.RegistrationID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) clear(ctx context.Context, id uint) error {
	var old previewschema.PreviewShot
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("registration_id = ?", id).Limit(1).Find(&old).Error; err != nil {
			return err
		}
		return tx.Where("registration_id = ?", id).Delete(&previewschema.PreviewShot{}).Error
	})
	if err == nil {
		s.removeFiles(old.Files)
	}
	return err
}

func (s *Service) removeFiles(files []blob.Ref) {
	if s.blobs == nil || len(files) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, ref := range files {
		_ = s.blobs.Delete(ctx, ref)
	}
}

func (s *Service) Thumbnail(ctx context.Context, id uint) previewapi.Thumbnail {
	var r previewschema.PreviewShot
	if err := s.db.WithContext(ctx).Where("registration_id = ?", id).Limit(1).Find(&r).Error; err != nil {
		return previewapi.Thumbnail{Failed: true}
	}
	return thumbnail(r)
}

func thumbnail(r previewschema.PreviewShot) previewapi.Thumbnail {
	pending := r.LeaseUntil > time.Now().Unix()
	return previewapi.Thumbnail{Version: r.Version, TakenAt: r.TakenAt, Pending: pending, Failed: r.Failed || r.LeaseUntil > 0 && !pending}
}

func (s *Service) ChangeShot(ctx context.Context, session string, id uint, refresh bool) error {
	rec, err := s.ActivePreview(session)
	if err != nil || rec == nil || id == 0 || rec.RegistrationID != id {
		return errShot
	}
	if !refresh {
		return s.clear(ctx, id)
	}
	return s.queueShot(ctx, *rec)
}

func (s *Service) ReadShot(ctx context.Context, session string, id uint, version string, width int) ([]byte, error) {
	if s.blobs == nil || version == "" || id == 0 {
		return nil, errShot
	}
	var r previewschema.PreviewShot
	q := s.db.WithContext(ctx)
	reg := q.Model(&previewschema.SessionPreviewPort{}).Select("id").Where("session_id = ?", session)
	if err := q.Where("registration_id = ? AND version = ? AND registration_id IN (?)", id, version, reg).Take(&r).Error; err != nil {
		return nil, errShot
	}
	if enabled, err := s.AutoShots(ctx, r.ProjectID); err != nil || !enabled {
		return nil, errShot
	}
	for i, w := range shotSizes {
		if w != width || len(r.Files) != len(shotSizes) {
			continue
		}
		reader, _, err := s.blobs.Open(ctx, r.Files[i])
		if err != nil {
			return nil, err
		}
		defer func() { _ = reader.Close() }()
		return io.ReadAll(io.LimitReader(reader, 3<<20))
	}
	return nil, errShot
}

// Claim by registration and attempt. Late workers cannot publish after a
// replacement, clear, or lease takeover. Reading a list never claims a job.
func (s *Service) queueShot(ctx context.Context, rec previewtypes.PreviewPort) error {
	if s.opts.Allocation == nil || s.blobs == nil || s.shots == nil || rec.Port <= 0 || rec.RegistrationID == 0 {
		return errShot
	}
	chat, sb := s.opts.Allocation(ctx, rec.SessionID, "")
	if sb == nil || sb.Name != rec.SandboxName || chat.ProjectID == "" {
		return errShot
	}
	if enabled, err := s.AutoShots(ctx, chat.ProjectID); err != nil || !enabled {
		return errShot
	}
	target, ok := address.Unmount(rec.ProxyURL, rec.SessionID, rec.Port)
	if !ok {
		return errShot
	}
	row := previewschema.PreviewShot{RegistrationID: rec.RegistrationID, ProjectID: chat.ProjectID}
	attempt := uuid.NewString()
	claimed := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockRegistration(tx, rec); err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
		now := time.Now()
		result := tx.Model(&row).Where("lease_until <= ?", now.Unix()).Updates(map[string]any{"lease_until": now.Add(time.Minute).Unix(), "attempt": attempt, "failed": false})
		claimed = result.RowsAffected == 1
		return result.Error
	})
	if err != nil || !claimed {
		return err
	}
	go s.capture(rec, chat.ProjectID, attempt, target.Entry)
	return nil
}

func lockRegistration(tx *gorm.DB, rec previewtypes.PreviewPort) error {
	return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
		Take(&previewschema.SessionPreviewPort{}, "session_id = ? AND id = ?", rec.SessionID, rec.RegistrationID).Error
}

func (s *Service) capture(rec previewtypes.PreviewPort, project, attempt, entry string) {
	ctx, cancel := context.WithTimeout(s.background, 45*time.Second)
	defer cancel()
	id := rec.RegistrationID
	var files []blob.Ref
	published := false
	defer func() {
		if !published {
			s.removeFiles(files)
			s.db.Model(&previewschema.PreviewShot{}).Where("registration_id = ? AND attempt = ?", id, attempt).Updates(map[string]any{"failed": true, "lease_until": 0})
		}
	}()
	select {
	case s.shots <- struct{}{}:
		defer func() { <-s.shots }()
	case <-ctx.Done():
		return
	}
	valid := func() bool {
		sb, ok := s.binding(ctx, rec.SessionID, "")
		if !ok || !sb.Running || sb.Name != rec.SandboxName {
			return false
		}
		current, err := s.ActivePreview(rec.SessionID)
		if err != nil || current == nil || current.RegistrationID != id {
			return false
		}
		enabled, err := s.AutoShots(ctx, project)
		return enabled && err == nil
	}
	if !valid() {
		return
	}
	var jobs int64
	if s.db.WithContext(ctx).Model(&previewschema.PreviewShot{}).Where("registration_id = ? AND attempt = ?", id, attempt).Count(&jobs).Error != nil || jobs != 1 {
		return
	}
	input, _ := json.Marshal(map[string]any{"port": rec.Port, "entry": entry})
	script := "set -o pipefail\nprintf '%s' '" + base64.StdEncoding.EncodeToString(input) + "' | base64 -d | env -i PATH=/usr/local/bin:/usr/bin:/bin node /opt/grasp-runtime/current/bin/preview-shot.mjs"
	out, err := s.mgr.ExecScript(ctx, rec.SandboxName, 22*time.Second, "bash", script)
	if err != nil || len(out) > 4000000 || !valid() {
		return
	}
	var images [][]byte
	if json.Unmarshal([]byte(out), &images) != nil || len(images) != len(shotSizes) {
		return
	}
	for i, data := range images {
		if !shotImage(data, shotSizes[i]) {
			return
		}
		file, err := s.blobs.Put(ctx, bytes.NewReader(data), blob.Meta{MimeType: "image/webp", Size: int64(len(data))})
		if err != nil {
			return
		}
		files = append(files, file)
	}
	var old previewschema.PreviewShot
	if !valid() {
		return
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockRegistration(tx, rec); err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&old, "registration_id = ? AND attempt = ?", id, attempt).Error; err != nil {
			return err
		}
		next := previewschema.PreviewShot{Files: files, Version: attempt, TakenAt: time.Now().UnixMilli()}
		return tx.Model(&previewschema.PreviewShot{}).Where("registration_id = ? AND attempt = ?", id, attempt).Select("Files", "Version", "TakenAt", "LeaseUntil", "Failed").Updates(&next).Error
	})
	if err == nil {
		published = true
		s.removeFiles(old.Files)
	}
}

// Chromium emits VP8X for captured pages with a color profile.
func shotImage(b []byte, width int) bool {
	if len(b) < 30 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" || int(binary.LittleEndian.Uint32(b[4:8]))+8 != len(b) {
		return false
	}
	u24 := func(data []byte) int { return int(data[0]) | int(data[1])<<8 | int(data[2])<<16 }
	switch string(b[12:16]) {
	case "VP8X":
		return b[20]&2 == 0 && u24(b[24:])+1 == width && u24(b[27:])+1 == width*9/16
	case "VP8 ":
		return int(binary.LittleEndian.Uint16(b[26:])&0x3fff) == width && int(binary.LittleEndian.Uint16(b[28:])&0x3fff) == width*9/16
	}
	return false
}

// RetireProject invalidates the old public addresses on archive. Delete
// referenced files before their durable pointers so retries remain possible.
func (s *Service) RetireProject(ctx context.Context, project string, sessions []string, purge bool) error {
	db := s.db.WithContext(ctx)
	if len(sessions) > 0 {
		q := db.Model(&previewschema.SessionPreviewPort{}).Where("session_id IN ?", sessions)
		if !purge {
			return q.Updates(map[string]any{"expose_key": nil, "healthy": false}).Error
		}
		if err := q.Delete(&previewschema.SessionPreviewPort{}).Error; err != nil {
			return err
		}
	}
	if !purge {
		return nil
	}
	if err := s.purgeShots(ctx, db.Where("project_id = ?", project)); err != nil {
		return err
	}
	return db.Where("project_id = ?", project).Delete(&previewschema.PreviewPolicy{}).Error
}
