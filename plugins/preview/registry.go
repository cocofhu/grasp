package preview

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// Runtime resolves a preview against its current sandbox.
type Runtime interface {
	ConnectionID(string) (string, error)
	ApplicationDialer(context.Context, string, int) (func(context.Context) (net.Conn, error), error)
	Status(context.Context, string) string
	ExecScript(context.Context, string, time.Duration, string, string) (string, error)
	PrepareScript(context.Context, string, time.Duration, string, string) (func(context.Context) (string, error), error)
}

// Service persists active preview registrations and resolves their upstreams.
type Service struct {
	blobs      blob.Store
	background context.Context
	shots      chan struct{}
	db         *gorm.DB
	mgr        Runtime
	opts       Options
	cleanup    cleanupProgress

	mu      sync.Mutex
	desktop previewapi.Desktop
	locks   map[string]*previewLock
}

// Options supplies the owners of preview inputs.
type Options struct {
	Sessions conversationapi.PreviewQueries
	Agents   agentapi.Getter
	Policy   *Policy

	Allocation func(ctx context.Context, sessionID, user string) (conversationapi.ChatBinding, *sandboxrecord.Resident)
}

// New opens preview registrations on the application's database connection.
func New(db *gorm.DB, mgr Runtime, opts Options) *Service {
	return &Service{db: db, mgr: mgr, opts: opts, background: context.Background()}
}

func (s *Service) ReplacePreview(ctx context.Context, rec previewtypes.PreviewPort) error {
	var exposeKey *string
	if k := strings.TrimSpace(rec.ExposeKey); k != "" {
		exposeKey = &k
	}
	row := previewschema.SessionPreviewPort{
		SessionID: rec.SessionID,
		Kind:      rec.Kind, Port: rec.Port, ExternalURL: rec.URL, Label: rec.Label,
		ProxyURL: rec.ProxyURL, SandboxName: rec.SandboxName,
		ExposeStrategy: strings.TrimSpace(rec.ExposeStrategy), ExposeKey: exposeKey, Healthy: rec.Healthy,
		KeepalivePID: rec.KeepalivePID, RegisteredAt: rec.RegisteredAt,
	}
	if strings.TrimSpace(string(row.Kind)) == "" {
		if strings.TrimSpace(row.ExternalURL) != "" {
			row.Kind = previewtypes.PreviewPortKindURL
		} else {
			row.Kind = previewtypes.PreviewPortKindPort
		}
	}
	var previous previewschema.SessionPreviewPort
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if s.blobs != nil {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("session_id = ?", rec.SessionID).Limit(1).Find(&previous).Error; err != nil {
				return err
			}
		}
		selector := tx.Where("session_id = ?", rec.SessionID)
		if err := selector.Delete(&previewschema.SessionPreviewPort{}).Error; err != nil {
			return err
		}
		return tx.Create(&row).Error
	})
	if err == nil && previous.ID != 0 {
		go func() {
			ctx, cancel := context.WithTimeout(s.background, 10*time.Second)
			defer cancel()
			_ = s.collectRetired(ctx, previous.ID)
		}()
	}
	if err == nil && s.blobs != nil && rec.Port > 0 {
		rec.RegistrationID = row.ID
		_ = s.queueShot(ctx, rec)
	}
	return err
}

// ActivePreview returns the session's registration, or nil when none.
func (s *Service) ActivePreview(sessionID string) (*previewtypes.PreviewPort, error) {
	return s.visiblePreview(s.db.Where("session_id = ?", sessionID))
}

// Resolve transport information from current grants and Runner policy on each read.
func (s *Service) visiblePreview(q *gorm.DB) (*previewtypes.PreviewPort, error) {
	rec, err := s.findPreview(q)
	if rec != nil && !message.IsProjectChat(rec.SessionID) && s.DirectPreview(rec.SessionID) {
		rec.Mode = previewtypes.PreviewModeDirect
		rec.DirectURL = s.addressesFor(rec.SandboxName).DirectURL(context.Background(), *rec)
	}
	return rec, err
}

// PreviewByExposeKey looks up the active preview registration bound to an inbound expose key.
func (s *Service) PreviewByExposeKey(key string) (*previewtypes.PreviewPort, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, nil
	}
	return s.visiblePreview(s.db.Where("expose_key = ?", key))
}

func (s *Service) findPreview(q *gorm.DB) (*previewtypes.PreviewPort, error) {
	var row previewschema.SessionPreviewPort
	err := q.First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	exposeKey := ""
	if row.ExposeKey != nil {
		exposeKey = *row.ExposeKey
	}
	return &previewtypes.PreviewPort{
		RegistrationID: row.ID, SessionID: row.SessionID, Kind: row.Kind,
		Port: row.Port, URL: row.ExternalURL, Label: row.Label,
		ProxyURL: row.ProxyURL, SandboxName: row.SandboxName,
		ExposeStrategy: row.ExposeStrategy, ExposeKey: exposeKey, Healthy: row.Healthy,
		KeepalivePID: row.KeepalivePID, RegisteredAt: row.RegisteredAt,
	}, nil
}

// A replacement always gets a new row, even for the same session and port.
func (s *Service) UpdatePreviewHealth(registrationID uint, healthy bool) error {
	return s.db.Model(&previewschema.SessionPreviewPort{}).
		Where("id = ? AND healthy <> ?", registrationID, healthy).
		Update("healthy", healthy).Error
}

// SandboxForSession returns the allocation name for a session.
func (s *Service) SandboxForSession(sessionID string) (string, bool) {
	row, ok := s.PreviewSandbox(sessionID)
	return row.Name, ok
}

// PreviewSandbox resolves the current sandbox of a session.
func (s *Service) PreviewSandbox(sessionID string) (sandboxapi.PreviewBinding, bool) {
	return s.binding(context.Background(), sessionID, "")
}

// ConversationPreviewSession checks the current Conversation sandbox against its owner.
func (s *Service) ConversationPreviewSession(sessionID, user string) (sandboxapi.PreviewBinding, bool) {
	if user == "" {
		return sandboxapi.PreviewBinding{}, false
	}
	row, ok := s.binding(context.Background(), sessionID, user)
	return row, ok && row.Running
}

// previewConnection returns the owning gateway connection ID for sandboxName.
// Returns ("", false) when the sandbox manager is absent or the binding is invalid.
func (s *Service) previewConnection(sandboxName string) (string, bool) {
	if s.mgr == nil || strings.TrimSpace(sandboxName) == "" {
		return "", false
	}
	connID, err := s.mgr.ConnectionID(sandboxName)
	if err != nil {
		return "", false
	}
	return connID, true
}

// DirectPreview checks the current session's Agent permission.
func (s *Service) DirectPreview(sessionID string) bool {
	row, ok := s.PreviewSandbox(sessionID)
	if !ok || s.opts.Agents == nil {
		return false
	}
	agent, ok := s.opts.Agents.Get(row.Profile)
	return ok && agent.Capabilities.CanPreview()
}
