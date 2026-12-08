package preview

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	previewapi "github.com/cocofhu/grasp/internal/preview/api"
	runapi "github.com/cocofhu/grasp/internal/run/api"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

// Service persists active preview registrations and resolves their upstreams.
type Service struct {
	db   *gorm.DB
	mgr  *sandbox.Manager
	opts Options
}

// Options supplies the owners of preview inputs and optional desktop support.
type Options struct {
	Agents          agentapi.Getter
	Runs            runapi.PreviewCatalog
	Sandboxes       sandboxapi.PreviewRecords
	ShowDesktopURL  func(ctx context.Context, sandboxName, ip, url string) error
	SandboxLanguage func(solo bool, threadID, runID, nodeID string) lang.Tag
}

// New opens preview registrations on the application's database connection.
func New(db *gorm.DB, mgr *sandbox.Manager, opts Options) *Service {
	return &Service{db: db, mgr: mgr, opts: opts}
}

// SetAgentsForTest replaces the Agent reader for test fixtures that exercise catalog changes.
func (s *Service) SetAgentsForTest(agents agentapi.Getter) { s.opts.Agents = agents }

// SandboxAgentLanguage returns the language of the Agent bound to this sandbox.
func (s *Service) SandboxAgentLanguage(solo bool, threadID, runID, nodeID string) lang.Tag {
	if s == nil || s.opts.SandboxLanguage == nil {
		return lang.Default
	}
	return s.opts.SandboxLanguage(solo, threadID, runID, nodeID)
}

func (s *Service) ReplacePreview(rec previewapi.PreviewPort) error {
	var exposeKey *string
	if k := strings.TrimSpace(rec.ExposeKey); k != "" {
		exposeKey = &k
	}
	row := models.RunPreviewPort{
		RunID: rec.RunID, NodeID: rec.NodeID,
		Kind: rec.Kind, Port: rec.Port, ExternalURL: rec.URL, Label: rec.Label,
		ProxyURL: rec.ProxyURL, SandboxName: rec.SandboxName, Host: rec.Host, InjectorPort: rec.InjectorPort,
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
		selector := tx.Where("run_id = ? AND node_id = ?", rec.RunID, rec.NodeID)
		if strings.TrimSpace(rec.SandboxName) != "" {
			selector = tx.Where(
				"sandbox_name = ? OR (run_id = ? AND node_id = ?)",
				rec.SandboxName, rec.RunID, rec.NodeID,
			)
		}
		if err := selector.Delete(&models.RunPreviewPort{}).Error; err != nil {
			return err
		}
		return tx.Create(&row).Error
	})
}

// ActivePreview returns the run/node's registration, or nil when none.
func (s *Service) ActivePreview(runID, nodeID string) (*previewapi.PreviewPort, error) {
	return s.findPreview(s.db.Where("run_id = ? AND node_id = ?", runID, nodeID))
}

// ActivePreviewForSandbox returns the sandbox's registration, whichever
// run/node owns it, or nil when none.
func (s *Service) ActivePreviewForSandbox(sandboxName string) (*previewapi.PreviewPort, error) {
	if strings.TrimSpace(sandboxName) == "" {
		return nil, nil
	}
	return s.findPreview(s.db.Where("sandbox_name = ?", sandboxName))
}

// GetPreviewPort returns the run/node's registration when it serves port.
func (s *Service) GetPreviewPort(runID, nodeID string, port int) (*previewapi.PreviewPort, bool) {
	rec, err := s.findPreview(s.db.Where("run_id = ? AND node_id = ? AND port = ?", runID, nodeID, port))
	return rec, err == nil && rec != nil
}

// PreviewByExposeKey looks up the active preview registration bound to an inbound expose key.
func (s *Service) PreviewByExposeKey(key string) (*previewapi.PreviewPort, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, nil
	}
	return s.findPreview(s.db.Where("expose_key = ?", key))
}

func (s *Service) findPreview(q *gorm.DB) (*previewapi.PreviewPort, error) {
	var row models.RunPreviewPort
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
	return &previewapi.PreviewPort{
		RunID: row.RunID, NodeID: row.NodeID, Kind: row.Kind,
		Port: row.Port, URL: row.ExternalURL, Label: row.Label,
		ProxyURL: row.ProxyURL, SandboxName: row.SandboxName, Host: row.Host, InjectorPort: row.InjectorPort,
		ExposeStrategy: row.ExposeStrategy, ExposeKey: exposeKey, Healthy: row.Healthy,
		KeepalivePID: row.KeepalivePID, RegisteredAt: row.RegisteredAt,
	}, nil
}

func (s *Service) UpdatePreviewHealth(runID, nodeID string, port int, healthy bool) error {
	return s.db.Model(&models.RunPreviewPort{}).
		Where("run_id = ? AND node_id = ? AND port = ?", runID, nodeID, port).
		Update("healthy", healthy).Error
}

// UpdatePreviewHost persists the resolved upstream host so subsequent proxy
// requests (or a split-out proxy service) can dial it without re-resolving the
// container IP through the sandbox manager.
func (s *Service) UpdatePreviewHost(runID, nodeID string, port int, host string) error {
	return s.db.Model(&models.RunPreviewPort{}).
		Where("run_id = ? AND node_id = ? AND port = ?", runID, nodeID, port).
		Update("host", host).Error
}

// ContainerIP resolves the sandbox container's bridge IP (used at registration
// to persist an upstream host, and by the proxy to self-heal a stale host after
// a container restart).
func (s *Service) ContainerIP(ctx context.Context, sandboxName string) (string, error) {
	if s.mgr == nil || sandboxName == "" {
		return "", fmt.Errorf("no sandbox manager")
	}
	return s.mgr.ContainerIP(ctx, sandboxName)
}

// SandboxForRunNode returns the docker container name for a run/node sandbox.
func (s *Service) SandboxForRunNode(runID, nodeID string) (string, bool) {
	row, ok := s.PreviewSandbox(runID, nodeID)
	return row.Name, ok
}

// PreviewSandbox resolves the current sandbox of a workflow node or Solo app.
func (s *Service) PreviewSandbox(runID, nodeID string) (sandboxapi.PreviewBinding, bool) {
	if s.opts.Sandboxes == nil || runID == "" || nodeID == "" {
		return sandboxapi.PreviewBinding{}, false
	}
	row, err := s.opts.Sandboxes.RunNode(runID, nodeID)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return sandboxapi.PreviewBinding{}, false
		}
		var ok bool
		row, _, ok = s.opts.Sandboxes.SoloNode(runID, nodeID)
		if !ok {
			return sandboxapi.PreviewBinding{}, false
		}
	}
	return row, strings.TrimSpace(row.Name) != ""
}

// SoloPreviewSession checks the current Solo sandbox against its owner.
func (s *Service) SoloPreviewSession(runID, user string) (sandboxapi.PreviewBinding, bool) {
	if s.opts.Sandboxes == nil {
		return sandboxapi.PreviewBinding{}, false
	}
	return s.opts.Sandboxes.OwnedSolo(runID, user)
}

// PinSoloArtifact updates the pin for the current Solo sandbox.
func (s *Service) PinSoloArtifact(runID, nodeID, name string) error {
	return s.opts.Sandboxes.PinSoloArtifact(runID, nodeID, name)
}

// SoloMCPBinding resolves a running Solo session's sandbox, Agent capabilities
// and frozen language, including after a server restart. Both the current
// session binding and the persisted Agent must exist.
// Nil capabilities preserve basic artifact access without granting node tools.
func (s *Service) SoloMCPBinding(runID string) (sandboxapi.PreviewBinding, *models.AgentCapabilities, lang.Tag, bool) {
	if s.opts.Sandboxes == nil {
		return sandboxapi.PreviewBinding{}, nil, lang.Default, false
	}
	row, language, ok := s.opts.Sandboxes.SoloNode(runID, models.SoloNodeID)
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

// PreviewUpstream resolves the reachable base URL (http://host:hostPort) for an
// in-sandbox app port via the gateway. The gateway publishes app ports on
// ephemeral host ports, so the platform must ask it for the address rather than
// dialing the container port directly. Empty/ok=false when unresolved.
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

// DirectPreview reports whether the node's Agent previews IP-direct, which is
// every Agent granted set_preview.
func (s *Service) DirectPreview(runID, nodeID string) bool {
	if s.opts.Runs == nil || runID == "" || nodeID == "" {
		return false
	}
	canPreview, err := s.opts.Runs.NodeCanPreview(runID, nodeID)
	if err == nil {
		return canPreview
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) || nodeID != models.SoloNodeID {
		return false
	}
	_, caps, _, ok := s.SoloMCPBinding(runID)
	return ok && caps.CanPreview()
}

// EnsurePublishedPort asks the gateway to map port onto the K8s Service/LB
// (no-op / not found on Docker after create). Returns http://host:port.
func (s *Service) EnsurePublishedPort(ctx context.Context, sandboxName string, port int) (string, bool) {
	if s.mgr == nil || sandboxName == "" || port <= 0 {
		return "", false
	}
	addr, err := s.mgr.PublishPort(ctx, sandboxName, port)
	if err != nil || strings.TrimSpace(addr) == "" {
		return "", false
	}
	return "http://" + addr, true
}

// ProbeHTTPPort reports whether the preview is actually reachable the way the
// reverse proxy reaches it: an HTTP request from the platform to the gateway-
// published app address. Probing that path — rather than an in-container curl
// to 127.0.0.1 — makes "healthy" reflect real reachability: an app bound only
// to loopback would refuse the proxy's connection, which would otherwise report
// healthy=true and then 502 with a blank iframe.
func (s *Service) ProbeHTTPPort(ctx context.Context, sandboxName string, port int) bool {
	if s.mgr == nil || sandboxName == "" || port <= 0 {
		return false
	}
	if s.mgr.Status(ctx, sandboxName) != string(models.SandboxObservationRunning) {
		return false
	}
	base, ok := s.PreviewUpstream(ctx, sandboxName, port)
	return ok && probePreviewHTTP(ctx, base, 0)
}

// previewProbeClient judges only the first hop: an app that redirects "/" to
// a login page is healthy, and the injector marker is on that first response.
var previewProbeClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func probePreviewHTTP(ctx context.Context, base string, wantUpstream int) bool {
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
	return wantUpstream == 0 || resp.Header.Get(injectUpstreamHeader) == strconv.Itoa(wantUpstream)
}

// ProbeRegisteredPort checks the registered transport and resolves its current address.
func (s *Service) ProbeRegisteredPort(ctx context.Context, rec previewapi.PreviewPort) (string, bool) {
	port, want := rec.Port, 0
	if rec.InjectorPort > 0 {
		port, want = rec.InjectorPort, rec.Port
	}
	if base, ok := s.PreviewUpstream(ctx, rec.SandboxName, port); ok {
		return base, probePreviewHTTP(ctx, base, want)
	}
	if s.mgr != nil && s.mgr.Gateway() != nil && s.mgr.Gateway().UsesGatewayTransport(rec.SandboxName) {
		// A saved local port belongs to a previous Grasp process and may now
		// point at another sandbox. Gateway transport must resolve by ID.
		return "", false
	}
	// Older registrations only saved the injector address. Require its
	// upstream marker before trusting that it still serves the registered app.
	return rec.Host, want == 0 && rec.Host != "" && probePreviewHTTP(ctx, rec.Host, rec.Port)
}

// injectScript is the runtime bundle's injector script (symlink to the
// current bundle). Old bundles lack set-upstream and would start a second
// injector if called with it, hence the marker check.
const injectScript = "/usr/local/bin/preview-inject.sh"

// SwitchInjectUpstream asks the sandbox injector to serve the app on port
// behind PREVIEW_PORT (`preview-inject.sh set-upstream`).
func (s *Service) SwitchInjectUpstream(ctx context.Context, sandboxName string, port int) (previewapi.InjectSwitch, error) {
	if s.mgr == nil || sandboxName == "" || port <= 0 {
		return previewapi.InjectSwitch{}, fmt.Errorf("sandbox not available")
	}
	script := fmt.Sprintf(`s=%s
if [ ! -x "$s" ] || ! grep -q '^# grasp:set-upstream' "$s"; then
  echo result=%s
  exit 0
fi
exec "$s" set-upstream %d
`, injectScript, previewapi.InjectUnsupported, port)
	out, err := s.mgr.ExecScript(ctx, sandboxName, 15*time.Second, "bash", script)
	if err != nil {
		return previewapi.InjectSwitch{}, fmt.Errorf("set-upstream: %w: %s", err, lastNonEmptyLine(out))
	}
	return parseInjectSwitch(out)
}

// agentOutputMappingKey selects the product promoted into a preview workspace mapping.
//
//grasp:enum
type agentOutputMappingKey string

const (
	agentOutputMappingKeyResult      agentOutputMappingKey = "result"
	agentOutputMappingKeyPreviewPort agentOutputMappingKey = "preview_port"
)

// parseInjectSwitch reads the last "result=<status> preview_port=<n>" line.
func parseInjectSwitch(out string) (previewapi.InjectSwitch, error) {
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "result=") {
			continue
		}
		var res previewapi.InjectSwitch
		for _, f := range strings.Fields(line) {
			k, v, _ := strings.Cut(f, "=")
			switch k {
			case string(agentOutputMappingKeyResult):
				res.Result = v
			case string(agentOutputMappingKeyPreviewPort):
				res.PreviewPort, _ = strconv.Atoi(v)
			}
		}
		return res, nil
	}
	return previewapi.InjectSwitch{}, fmt.Errorf("set-upstream: no result line: %s", lastNonEmptyLine(out))
}

// ProbeInjectUpstream requests PREVIEW_PORT the way reviewers do and checks
// the injector's X-Grasp-Upstream header names want, so a stale app still on
// PREVIEW_PORT cannot pass for the switched one.
func (s *Service) ProbeInjectUpstream(ctx context.Context, sandboxName string, previewPort, want int) bool {
	if s.mgr == nil || sandboxName == "" || previewPort <= 0 || want <= 0 {
		return false
	}
	base, ok := s.PreviewUpstream(ctx, sandboxName, previewPort)
	return ok && probePreviewHTTP(ctx, base, want)
}

// injectUpstreamHeader mirrors previewinject.UpstreamHeader in the sandbox.
const injectUpstreamHeader = "X-Grasp-Upstream"

// ShowPreviewOnDesktop puts the app at http://127.0.0.1:<port>/ on the
// sandbox desktop in the background, so whoever opens the VNC preview sees it
// on the same screen the Agent's browser drives.
func (s *Service) ShowPreviewOnDesktop(sandboxName string, port int) {
	if s.opts.ShowDesktopURL == nil || sandboxName == "" || port <= 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		ip, err := s.ContainerIP(ctx, sandboxName)
		if err == nil && ip != "" {
			err = s.opts.ShowDesktopURL(ctx, sandboxName, ip, fmt.Sprintf("http://127.0.0.1:%d/", port))
		}
		if err != nil {
			log.Debug().Str("sandbox", sandboxName).Int("port", port).Err(err).Msg("show preview on desktop failed")
		}
	}()
}
