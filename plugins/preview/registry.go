package preview

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// Runtime resolves a preview against its current sandbox.
type Runtime interface {
	ConnectionID(string) (string, error)
	HostForPort(context.Context, string, int) (string, error)
	Status(context.Context, string) string
	ExecScript(context.Context, string, time.Duration, string, string) (string, error)
}

// Service persists active preview registrations and resolves their upstreams.
type Service struct {
	db   *gorm.DB
	mgr  Runtime
	opts Options

	mu      sync.Mutex
	desktop previewapi.Desktop
	locks   map[string]*previewLock
}

// Options supplies the owners of preview inputs.
type Options struct {
	Agents agentapi.Getter
	Policy *Policy

	Allocation func(ctx context.Context, sessionID, user string) (conversationapi.ChatBinding, *sandboxrecord.Resident)
}

// New opens preview registrations on the application's database connection.
func New(db *gorm.DB, mgr Runtime, opts Options) *Service {
	return &Service{db: db, mgr: mgr, opts: opts}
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
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		selector := tx.Where("session_id = ?", rec.SessionID)
		if err := selector.Delete(&previewschema.SessionPreviewPort{}).Error; err != nil {
			return err
		}
		return tx.Create(&row).Error
	})
}

// ActivePreview returns the session's registration, or nil when none.
func (s *Service) ActivePreview(sessionID string) (*previewtypes.PreviewPort, error) {
	return s.visiblePreview(s.db.Where("session_id = ?", sessionID))
}

// Resolve transport information from current grants and Runner policy on each read.
func (s *Service) visiblePreview(q *gorm.DB) (*previewtypes.PreviewPort, error) {
	rec, err := s.findPreview(q)
	if rec != nil && s.DirectPreview(rec.SessionID) {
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

// PreviewUpstream resolves an application on the current Runtime.
func (s *Service) PreviewUpstream(ctx context.Context, sandboxName string, port int) (string, bool) {
	if s.mgr == nil || sandboxName == "" || port <= 0 {
		return "", false
	}
	addr, err := s.mgr.HostForPort(ctx, sandboxName, port)
	if err != nil || strings.TrimSpace(addr) == "" {
		return "", false
	}
	return "http://" + addr, true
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

// ProbeHTTPPort checks the application through the current Runtime.
func (s *Service) ProbeHTTPPort(ctx context.Context, sandboxName string, port int) bool {
	if s.mgr == nil || sandboxName == "" || port <= 0 {
		return false
	}
	if s.mgr.Status(ctx, sandboxName) != string(sandboxstate.SandboxObservationRunning) {
		return false
	}
	base, ok := s.PreviewUpstream(ctx, sandboxName, port)
	return ok && probePreviewHTTP(ctx, base)
}

// previewProbeClient judges only the first hop: an app that redirects "/" to
// a login page is healthy.
var previewProbeClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func probePreviewHTTP(ctx context.Context, base string) bool {
	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, base+"/", nil)
	if err != nil {
		return false
	}
	resp, err := previewProbeClient.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	// Any HTTP response means the proxy's dial will succeed; the proxy passes
	// non-2xx through unchanged (only a failed dial becomes 502), so a reachable
	// server — whatever its status — counts as healthy.
	return true
}

// ProbeRegisteredPort resolves the live endpoint and records health only for
// the registration that was probed, even if set_preview replaced it meanwhile.
func (s *Service) ProbeRegisteredPort(ctx context.Context, rec previewtypes.PreviewPort) (string, bool) {
	base, ok := s.PreviewUpstream(ctx, rec.SandboxName, rec.Port)
	healthy := ok && probePreviewHTTP(ctx, base)
	if healthy != rec.Healthy && rec.RegistrationID != 0 {
		if err := s.UpdatePreviewHealth(rec.RegistrationID, healthy); err != nil {
			log.Warn().Err(err).Str("sessionId", rec.SessionID).Int("port", rec.Port).
				Msg("persist preview health failed")
		}
	}
	return base, healthy
}
