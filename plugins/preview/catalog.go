package preview

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
)

var errMissingSessions = errors.New("preview requires conversation queries")

// ProjectPreviews joins only the selected user's chats to active registrations.
// It never loads the full conversation view or resolves public preview URLs.
func (s *Service) ProjectPreviews(ctx context.Context, owner, project, space string, offset int, enabled bool) ([]previewapi.ProjectPreview, int64, error) {
	if s.opts.Sessions == nil {
		return nil, 0, errMissingSessions
	}
	scope := s.opts.Sessions.PreviewSessions(ctx, owner, project, space)
	q := s.db.WithContext(ctx).Model(&previewschema.SessionPreviewPort{}).
		Joins("JOIN ? AS visible ON visible.id = session_preview_ports.session_id", scope)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []struct {
		SessionID, SpaceID, Title, ExternalURL, Label string
		Registration, SandboxID                       uint
		Status                                        sessionstate.Status
		Port                                          int
		Healthy                                       bool
		RegisteredAt                                  time.Time
	}
	err := q.Select("session_preview_ports.id AS registration, session_id, external_url, label, port, healthy, registered_at, visible.title, visible.space_id, visible.sandbox_id, visible.status").
		Order("visible.updated_at DESC, visible.id").Offset(offset).Limit(24).Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	var ids []uint
	for _, r := range rows {
		if enabled && r.ExternalURL == "" {
			ids = append(ids, r.Registration)
		}
	}
	shots, err := s.catalogThumbnails(ctx, project, ids)
	if err != nil {
		return nil, 0, err
	}
	items := make([]previewapi.ProjectPreview, 0, len(rows))
	running := make(map[uint]bool)
	for _, r := range rows {
		item := previewapi.ProjectPreview{SessionID: r.SessionID, SpaceID: r.SpaceID, Title: r.Title, Registration: r.Registration, Label: r.Label, Port: r.Port}
		if r.ExternalURL != "" {
			if addr, err := url.Parse(r.ExternalURL); err == nil {
				item.Domain = addr.Hostname()
			}
		} else {
			if enabled {
				shot := shots[r.Registration]
				item.Thumbnail = &shot
			}
			if r.Status == sessionstate.Running && r.SandboxID != 0 {
				if _, ok := running[r.SandboxID]; !ok {
					bound, ok := s.binding(ctx, r.SessionID, owner)
					running[r.SandboxID] = ok && bound.ID == r.SandboxID && bound.Running
				}
				item.Running = running[r.SandboxID]
				// Registration probes a local app before saving it. Legacy entries
				// without that record must not imply a failed check.
				if item.Running && !r.RegisteredAt.IsZero() && r.Port > 0 {
					item.Healthy = &r.Healthy
				}
			}
		}
		items = append(items, item)
	}
	return items, total, nil
}

func (s *Service) catalogThumbnails(ctx context.Context, project string, ids []uint) (map[uint]previewapi.Thumbnail, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var data []previewschema.PreviewShot
	if err := s.db.WithContext(ctx).Select("registration_id", "version", "taken_at", "lease_until", "failed").
		Where("project_id = ? AND registration_id IN ?", project, ids).Find(&data).Error; err != nil {
		return nil, err
	}
	shots := make(map[uint]previewapi.Thumbnail, len(data))
	for _, r := range data {
		shots[r.RegistrationID] = thumbnail(r)
	}
	return shots, nil
}
