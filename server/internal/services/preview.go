package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/browser"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

// PreviewService persists the active preview registration and implements sandbox ops.
type PreviewService struct {
	db      *gorm.DB
	mgr     *sandbox.Manager
	browser *browser.Service
	agents  AgentGetter
}

// SetAgents wires the persisted Agent capabilities used by Solo previews.
func (s *PreviewService) SetAgents(agents AgentGetter) { s.agents = agents }

// NewPreviewService builds a preview store backed by the platform DB.
func NewPreviewService(db *gorm.DB, mgr *sandbox.Manager) *PreviewService {
	return &PreviewService{db: db, mgr: mgr}
}

// SetBrowser wires the in-sandbox VNC helper set_preview uses to put the app
// on the sandbox desktop (before a reviewer opens the noVNC tab).
func (s *PreviewService) SetBrowser(b *browser.Service) { s.browser = b }

func (s *PreviewService) ReplacePreview(rec mcp.PreviewPort) error {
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
	if strings.TrimSpace(row.Kind) == "" {
		if strings.TrimSpace(row.ExternalURL) != "" {
			row.Kind = mcp.PreviewKindURL
		} else {
			row.Kind = mcp.PreviewKindPort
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
func (s *PreviewService) ActivePreview(runID, nodeID string) (*mcp.PreviewPort, error) {
	return s.findPreview(s.db.Where("run_id = ? AND node_id = ?", runID, nodeID))
}

// ActivePreviewForSandbox returns the sandbox's registration, whichever
// run/node owns it, or nil when none.
func (s *PreviewService) ActivePreviewForSandbox(sandboxName string) (*mcp.PreviewPort, error) {
	if strings.TrimSpace(sandboxName) == "" {
		return nil, nil
	}
	return s.findPreview(s.db.Where("sandbox_name = ?", sandboxName))
}

// GetPreviewPort returns the run/node's registration when it serves port.
func (s *PreviewService) GetPreviewPort(runID, nodeID string, port int) (*mcp.PreviewPort, bool) {
	rec, err := s.findPreview(s.db.Where("run_id = ? AND node_id = ? AND port = ?", runID, nodeID, port))
	return rec, err == nil && rec != nil
}

// PreviewByExposeKey looks up the active preview registration bound to an inbound expose key.
func (s *PreviewService) PreviewByExposeKey(key string) (*mcp.PreviewPort, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, nil
	}
	return s.findPreview(s.db.Where("expose_key = ?", key))
}

func (s *PreviewService) findPreview(q *gorm.DB) (*mcp.PreviewPort, error) {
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
	return &mcp.PreviewPort{
		RunID: row.RunID, NodeID: row.NodeID, Kind: row.Kind,
		Port: row.Port, URL: row.ExternalURL, Label: row.Label,
		ProxyURL: row.ProxyURL, SandboxName: row.SandboxName, Host: row.Host, InjectorPort: row.InjectorPort,
		ExposeStrategy: row.ExposeStrategy, ExposeKey: exposeKey, Healthy: row.Healthy,
		KeepalivePID: row.KeepalivePID, RegisteredAt: row.RegisteredAt,
	}, nil
}

func (s *PreviewService) UpdatePreviewHealth(runID, nodeID string, port int, healthy bool) error {
	return s.db.Model(&models.RunPreviewPort{}).
		Where("run_id = ? AND node_id = ? AND port = ?", runID, nodeID, port).
		Update("healthy", healthy).Error
}

// UpdatePreviewHost persists the resolved upstream host so subsequent proxy
// requests (or a split-out proxy service) can dial it without re-resolving the
// container IP through the sandbox manager.
func (s *PreviewService) UpdatePreviewHost(runID, nodeID string, port int, host string) error {
	return s.db.Model(&models.RunPreviewPort{}).
		Where("run_id = ? AND node_id = ? AND port = ?", runID, nodeID, port).
		Update("host", host).Error
}

// ContainerIP resolves the sandbox container's bridge IP (used at registration
// to persist an upstream host, and by the proxy to self-heal a stale host after
// a container restart).
func (s *PreviewService) ContainerIP(ctx context.Context, sandboxName string) (string, error) {
	if s.mgr == nil || sandboxName == "" {
		return "", fmt.Errorf("no sandbox manager")
	}
	return s.mgr.ContainerIP(ctx, sandboxName)
}

// SandboxForRunNode returns the docker container name for a run/node sandbox.
func (s *PreviewService) SandboxForRunNode(runID, nodeID string) (string, bool) {
	row, ok := s.PreviewSandbox(runID, nodeID)
	return row.Name, ok
}

// PreviewSandbox resolves the current sandbox of a workflow node or Solo app.
func (s *PreviewService) PreviewSandbox(runID, nodeID string) (models.Sandbox, bool) {
	if s.db == nil || runID == "" || nodeID == "" {
		return models.Sandbox{}, false
	}
	row, err := runNodeSandboxRow(s.db, runID, nodeID)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return models.Sandbox{}, false
		}
		var ok bool
		row, _, ok = s.soloPreviewSandbox(runID, nodeID)
		if !ok {
			return models.Sandbox{}, false
		}
	}
	return row, strings.TrimSpace(row.Name) != ""
}

// soloPreviewSandbox resolves only the current sandbox of a running Solo
// session. Older rows have no NodeID; the MCP node has always been "solo".
// Checking the session's SandboxID also rejects previous restart generations.
func (s *PreviewService) soloPreviewSandbox(runID, nodeID string) (models.Sandbox, lang.Tag, bool) {
	if s.db == nil || runID == "" || nodeID != "solo" {
		return models.Sandbox{}, lang.ZH, false
	}
	var row struct {
		models.Sandbox
		AgentLanguage string
	}
	err := s.soloPreviewSandboxes(runID).Select("sandboxes.*, solo_sessions.agent_language").
		Order("sandboxes.updated_at desc").First(&row).Error
	return row.Sandbox, lang.OrDefault(lang.Tag(row.AgentLanguage)), err == nil && strings.TrimSpace(row.Name) != ""
}

func (s *PreviewService) soloPreviewSandboxes(runID string) *gorm.DB {
	return s.db.Model(&models.Sandbox{}).
		Joins("JOIN solo_sessions ON solo_sessions.sandbox_id = sandboxes.id AND solo_sessions.id = sandboxes.thread_id AND solo_sessions.agent_name = sandboxes.profile").
		Where("sandboxes.run_id = ? AND sandboxes.purpose = ? AND sandboxes.node_id IN ? AND solo_sessions.status = ?",
			runID, SandboxPurposeSolo, []string{"", "solo"}, models.SoloStatusRunning)
}

// SoloPreviewSession resolves the current Solo session for a direct preview
// and checks its owner before a drawer can use it.
func (s *PreviewService) SoloPreviewSession(runID, user string) (models.Sandbox, bool) {
	if s.db == nil || runID == "" || user == "" {
		return models.Sandbox{}, false
	}
	var sb models.Sandbox
	err := s.soloPreviewSandboxes(runID).Where("solo_sessions.user_id = ? AND sandboxes.status = ?", user, "running").First(&sb).Error
	return sb, err == nil
}

// PinSoloArtifact persists the pin only for the session's current sandbox.
func (s *PreviewService) PinSoloArtifact(runID, nodeID, name string) error {
	if nodeID != "solo" {
		return errors.New("Solo sandbox is not active")
	}
	result := s.db.Model(&models.Sandbox{}).
		Where("status = ? AND id IN (?)", "running", s.soloPreviewSandboxes(runID).Select("sandboxes.id")).
		UpdateColumn("preview_artifact", name)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("Solo sandbox is not active")
	}
	return nil
}

// SoloMCPBinding resolves a running Solo session's sandbox, Agent capabilities
// and frozen language, including after a server restart. Both the current
// session binding and the persisted Agent must exist.
// Nil capabilities preserve basic artifact access without granting node tools.
func (s *PreviewService) SoloMCPBinding(runID string) (models.Sandbox, *models.AgentCapabilities, lang.Tag, bool) {
	row, language, ok := s.soloPreviewSandbox(runID, "solo")
	if !ok || s.agents == nil {
		return models.Sandbox{}, nil, lang.ZH, false
	}
	agent, ok := s.agents.Get(row.Profile)
	if !ok {
		return models.Sandbox{}, nil, lang.ZH, false
	}
	return row, agent.Capabilities.Clone(), language, true
}

// SandboxAgentLanguage is the frozen language of the Agent that sb runs: the
// Solo session's, or the run graph node's.
func (s *PreviewService) SandboxAgentLanguage(sb models.Sandbox) lang.Tag {
	if s == nil || s.db == nil {
		return lang.ZH
	}
	if sb.Purpose == SandboxPurposeSolo {
		var session models.SoloSession
		if s.db.Select("agent_language").First(&session, "id = ?", sb.ThreadID).Error != nil {
			return lang.ZH
		}
		return lang.OrDefault(lang.Tag(session.AgentLanguage))
	}
	var run models.Run
	if s.db.Select("id", "graph").First(&run, "id = ?", sb.RunID).Error != nil {
		return lang.ZH
	}
	if node := run.Graph.FindNode(sb.NodeID); node != nil {
		return node.EffectiveLanguage()
	}
	return lang.ZH
}

// PreviewConnection returns the owning gateway connection ID for sandboxName.
// Returns ("", false) when the sandbox manager is absent or the binding is invalid.
func (s *PreviewService) PreviewConnection(sandboxName string) (string, bool) {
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
func (s *PreviewService) PreviewUpstream(ctx context.Context, sandboxName string, port int) (string, bool) {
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
func (s *PreviewService) DirectPreview(runID, nodeID string) bool {
	if s.db == nil || runID == "" || nodeID == "" {
		return false
	}
	var run models.Run
	err := s.db.Select("graph").Where("id = ?", runID).First(&run).Error
	if err == nil {
		n := run.Graph.FindNode(nodeID)
		return n != nil && n.Caps.CanPreview()
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) || nodeID != "solo" {
		return false
	}
	_, caps, _, ok := s.SoloMCPBinding(runID)
	return ok && caps.CanPreview()
}

// EnsurePublishedPort asks the gateway to map port onto the K8s Service/LB
// (no-op / not found on Docker after create). Returns http://host:port.
func (s *PreviewService) EnsurePublishedPort(ctx context.Context, sandboxName string, port int) (string, bool) {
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
func (s *PreviewService) ProbeHTTPPort(ctx context.Context, sandboxName string, port int) bool {
	if s.mgr == nil || sandboxName == "" || port <= 0 {
		return false
	}
	if s.mgr.Status(ctx, sandboxName) != "running" {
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
func (s *PreviewService) ProbeRegisteredPort(ctx context.Context, rec mcp.PreviewPort) (string, bool) {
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
func (s *PreviewService) SwitchInjectUpstream(ctx context.Context, sandboxName string, port int) (mcp.InjectSwitch, error) {
	if s.mgr == nil || sandboxName == "" || port <= 0 {
		return mcp.InjectSwitch{}, fmt.Errorf("sandbox not available")
	}
	script := fmt.Sprintf(`s=%s
if [ ! -x "$s" ] || ! grep -q '^# grasp:set-upstream' "$s"; then
  echo result=%s
  exit 0
fi
exec "$s" set-upstream %d
`, injectScript, mcp.InjectUnsupported, port)
	out, err := s.mgr.ExecScript(ctx, sandboxName, 15*time.Second, "bash", script)
	if err != nil {
		return mcp.InjectSwitch{}, fmt.Errorf("set-upstream: %w: %s", err, lastNonEmptyLine(out))
	}
	return parseInjectSwitch(out)
}

// parseInjectSwitch reads the last "result=<status> preview_port=<n>" line.
func parseInjectSwitch(out string) (mcp.InjectSwitch, error) {
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "result=") {
			continue
		}
		var res mcp.InjectSwitch
		for _, f := range strings.Fields(line) {
			k, v, _ := strings.Cut(f, "=")
			switch k {
			case "result":
				res.Result = v
			case "preview_port":
				res.PreviewPort, _ = strconv.Atoi(v)
			}
		}
		return res, nil
	}
	return mcp.InjectSwitch{}, fmt.Errorf("set-upstream: no result line: %s", lastNonEmptyLine(out))
}

// ProbeInjectUpstream requests PREVIEW_PORT the way reviewers do and checks
// the injector's X-Grasp-Upstream header names want, so a stale app still on
// PREVIEW_PORT cannot pass for the switched one.
func (s *PreviewService) ProbeInjectUpstream(ctx context.Context, sandboxName string, previewPort, want int) bool {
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
func (s *PreviewService) ShowPreviewOnDesktop(sandboxName string, port int) {
	if s.browser == nil || sandboxName == "" || port <= 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		ip, err := s.ContainerIP(ctx, sandboxName)
		if err == nil && ip != "" {
			err = s.browser.ShowURL(ctx, sandboxName, ip, fmt.Sprintf("http://127.0.0.1:%d/", port))
		}
		if err != nil {
			log.Debug().Str("sandbox", sandboxName).Int("port", port).Err(err).Msg("show preview on desktop failed")
		}
	}()
}
