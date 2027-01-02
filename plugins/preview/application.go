package preview

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

const applicationNetwork = "tcp"

// The loopback authority is for the application's Host and Origin checks.
// The only connection path is the dialer for this launch and port.
type application struct {
	host string
	dial func(context.Context) (net.Conn, error)
}

func (a application) Target() *url.URL {
	return &url.URL{Scheme: "http", Host: a.host}
}

func (a application) RoundTrip(req *http.Request) (*http.Response, error) {
	transport := &http.Transport{
		DisableKeepAlives:     true,
		ExpectContinueTimeout: time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if network != applicationNetwork || addr != a.host {
				return nil, errors.New("invalid application authority")
			}
			// net/http detaches pending dials from request cancellation.
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			stop := context.AfterFunc(req.Context(), cancel)
			defer stop()
			return a.dial(ctx)
		},
	}
	return transport.RoundTrip(req)
}

func (s *Service) application(ctx context.Context, name string, port int) (application, bool) {
	if s.mgr == nil || name == "" || port <= 0 || port > 65535 || previewPortReserved(port) {
		return application{}, false
	}
	dial, err := s.mgr.ApplicationDialer(ctx, name, port)
	if err != nil || dial == nil {
		return application{}, false
	}
	return application{host: "127.0.0.1:" + strconv.Itoa(port), dial: dial}, true
}

// ProbeHTTPPort checks a candidate port during set_preview, before registration.
func (s *Service) ProbeHTTPPort(ctx context.Context, name string, port int) bool {
	if s.mgr == nil || name == "" || port <= 0 || s.mgr.Status(ctx, name) != string(sandboxstate.SandboxObservationRunning) {
		return false
	}
	app, ok := s.application(ctx, name, port)
	return ok && probePreviewHTTP(ctx, app)
}

// Any response from the first hop counts, including redirects to external login.
func probePreviewHTTP(ctx context.Context, app application) bool {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, app.Target().String()+"/", nil)
	if err != nil {
		return false
	}
	resp, err := app.RoundTrip(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return true
}

// A wake or a health probe can race replacement on another controller.
// Recheck both the registration and the chat's allocation before each open.
func (s *Service) currentApplication(ctx context.Context, rec previewtypes.PreviewPort) bool {
	row, err := s.findPreview(s.db.WithContext(ctx).Where("session_id = ?", rec.SessionID))
	if err != nil || row == nil || row.RegistrationID != rec.RegistrationID ||
		row.Kind != previewtypes.PreviewPortKindPort || row.URL != "" || row.Port != rec.Port || row.SandboxName != rec.SandboxName {
		return false
	}
	sb, ok := s.binding(ctx, rec.SessionID, "")
	return ok && sb.Name == rec.SandboxName
}

// ProbeRegisteredPort returns the same launch for HTTP and upgrade requests.
// A late probe may only update the row on which it started.
func (s *Service) ProbeRegisteredPort(ctx context.Context, rec previewtypes.PreviewPort) (previewapi.Upstream, bool) {
	if rec.RegistrationID == 0 || rec.SessionID == "" || rec.Kind != previewtypes.PreviewPortKindPort || rec.URL != "" {
		return nil, false
	}
	app, ok := s.application(ctx, rec.SandboxName, rec.Port)
	dial := app.dial
	app.dial = func(ctx context.Context) (net.Conn, error) {
		if !s.currentApplication(ctx, rec) {
			return nil, errors.New("preview registration expired")
		}
		return dial(ctx)
	}
	healthy := ok && probePreviewHTTP(ctx, app)
	if healthy != rec.Healthy {
		if err := s.UpdatePreviewHealth(rec.RegistrationID, healthy); err != nil {
			log.Warn().Err(err).Str("session_ref", apperr.DiagnosticRef(rec.SessionID)).Int("port", rec.Port).
				Msg("persist preview health failed")
		}
	}
	if !healthy {
		return nil, false
	}
	return app, true
}
