package preview

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	previewtypes "github.com/cocofhu/grasp/internal/models/preview"
	previewschema "github.com/cocofhu/grasp/plugins/agent-loop/preview/schema"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxstorage "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// Runtime resolves a preview against its current sandbox and reads authorized files.
type Runtime interface {
	SessionHost(context.Context, string) (string, error)
	ConnectionID(string) (string, error)
	HostForPort(context.Context, string, int) (string, error)
	Status(context.Context, string) string
	ExecScript(context.Context, string, time.Duration, string, string) (string, error)
	ArtifactReader(context.Context, string) (func(context.Context, string) (io.ReadCloser, error), error)
}

// Service persists active preview registrations and resolves their upstreams.
type Service struct {
	db       *gorm.DB
	mgr      Runtime
	opts     Options
	bindings previewRecords
}

// Options supplies the owners of preview inputs and optional desktop support.
type Options struct {
	Agents agentapi.Getter

	CheckMembership func(context.Context, string) error
	Sessions        conversationapi.PreviewSessions
	ShowDesktopURL  func(ctx context.Context, sandboxName, ip, url string) error
}

// New opens preview registrations on the application's database connection.
func New(db *gorm.DB, mgr Runtime, opts Options) *Service {
	return &Service{db: db, mgr: mgr, opts: opts, bindings: previewRecords{
		sessions: opts.Sessions, checkMembership: opts.CheckMembership, residents: sandboxstorage.NewRecords(db),
	}}
}

// SetAgentsForTest replaces the Agent reader for test fixtures that exercise catalog changes.
func (s *Service) SetAgentsForTest(agents agentapi.Getter) { s.opts.Agents = agents }

func (s *Service) ReplacePreview(rec previewtypes.PreviewPort) error {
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
			row.Kind = models.PreviewPortKindURL
		} else {
			row.Kind = models.PreviewPortKindPort
		}
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		selector := tx.Where("session_id = ?", rec.SessionID)
		if err := selector.Delete(&previewschema.SessionPreviewPort{}).Error; err != nil {
			return err
		}
		return tx.Create(&row).Error
	})
}

// ActivePreview returns the session's registration, or nil when none.
func (s *Service) ActivePreview(sessionID string) (*previewtypes.PreviewPort, error) {
	return s.findPreview(s.db.Where("session_id = ?", sessionID))
}

// PreviewByExposeKey looks up the active preview registration bound to an inbound expose key.
func (s *Service) PreviewByExposeKey(key string) (*previewtypes.PreviewPort, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, nil
	}
	return s.findPreview(s.db.Where("expose_key = ?", key))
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

// SessionHost returns the current local session host for the desktop adapter.
func (s *Service) SessionHost(ctx context.Context, sandboxName string) (string, error) {
	if s.mgr == nil || sandboxName == "" {
		return "", fmt.Errorf("no sandbox manager")
	}
	return s.mgr.SessionHost(ctx, sandboxName)
}

// SandboxForSession returns the allocation name for a session.
func (s *Service) SandboxForSession(sessionID string) (string, bool) {
	row, ok := s.PreviewSandbox(sessionID)
	return row.Name, ok
}

// PreviewSandbox resolves the current sandbox of a session.
func (s *Service) PreviewSandbox(sessionID string) (sandboxapi.PreviewBinding, bool) {
	if s.bindings.sessions == nil || sessionID == "" {
		return sandboxapi.PreviewBinding{}, false
	}
	row, _, ok := s.bindings.Session(sessionID)
	return row, ok && strings.TrimSpace(row.Name) != ""
}

// ConversationPreviewSession checks the current Conversation sandbox against its owner.
func (s *Service) ConversationPreviewSession(sessionID, user string) (sandboxapi.PreviewBinding, bool) {
	if s.bindings.sessions == nil {
		return sandboxapi.PreviewBinding{}, false
	}
	return s.bindings.OwnedConversation(sessionID, user)
}

// PinConversationArtifact updates the pin for the current Conversation sandbox.
func (s *Service) PinConversationArtifact(sessionID, name string) error {
	return s.bindings.PinConversationArtifact(sessionID, name)
}

// ConversationMCPBinding resolves a running Conversation's sandbox, Agent capabilities
// and frozen language, including after a server restart. Both the current
// session binding and the persisted Agent must exist.
// Nil capabilities preserve basic artifact access without granting Agent tools.
func (s *Service) ConversationMCPBinding(sessionID string) (sandboxapi.PreviewBinding, *models.AgentCapabilities, lang.Tag, bool) {
	if s.bindings.sessions == nil {
		return sandboxapi.PreviewBinding{}, nil, lang.Default, false
	}
	row, language, ok := s.bindings.Session(sessionID)
	if !ok || s.opts.Agents == nil {
		return sandboxapi.PreviewBinding{}, nil, lang.Default, false
	}
	agent, ok := s.opts.Agents.Get(row.Profile)
	if !ok {
		return sandboxapi.PreviewBinding{}, nil, lang.Default, false
	}
	return row, agent.Capabilities.Clone(), language, true
}

// PreviewConnection returns the owning gateway connection ID for sandboxName.
// Returns ("", false) when the sandbox manager is absent or the binding is invalid.
func (s *Service) PreviewConnection(sandboxName string) (string, bool) {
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
	_, caps, _, ok := s.ConversationMCPBinding(sessionID)
	return ok && caps.CanPreview()
}

// ProbeHTTPPort checks the application through the current Runtime.
func (s *Service) ProbeHTTPPort(ctx context.Context, sandboxName string, port int) bool {
	if s.mgr == nil || sandboxName == "" || port <= 0 {
		return false
	}
	if s.mgr.Status(ctx, sandboxName) != string(models.SandboxObservationRunning) {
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

// ProbeRegisteredPort checks the registered transport and resolves its current address.
func (s *Service) ProbeRegisteredPort(ctx context.Context, rec previewtypes.PreviewPort) (string, bool) {
	if base, ok := s.PreviewUpstream(ctx, rec.SandboxName, rec.Port); ok {
		return base, probePreviewHTTP(ctx, base)
	}
	return "", false
}

func (s *Service) ShowPreviewOnDesktop(sandboxName string, port int) {
	if s.opts.ShowDesktopURL == nil || sandboxName == "" || port <= 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		host, err := s.SessionHost(ctx, sandboxName)
		if err == nil && host != "" {
			err = s.opts.ShowDesktopURL(ctx, sandboxName, host, fmt.Sprintf("http://127.0.0.1:%d/", port))
		}
		if err != nil {
			log.Debug().Str("sandbox", sandboxName).Int("port", port).Err(err).Msg("show preview on desktop failed")
		}
	}()
}
