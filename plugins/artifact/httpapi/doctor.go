package httpapi

import (
	"context"
	"crypto/subtle"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	artifactcodes "github.com/cocofhu/grasp/plugins/artifact/api/errcodes"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	transport "github.com/cocofhu/grasp/plugins/http/artifacts"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

type doctorSessions struct {
	mu       sync.Mutex
	sessions map[string]doctorArtifactSession
	closing  sync.WaitGroup
	closed   bool
}

// DoctorSessions shares an installation's temporary scopes across both routes.
func DoctorSessions(cfg transport.Config) gin.HandlerFunc {
	h := &doctorSessions{sessions: make(map[string]doctorArtifactSession)}
	if cfg.MCP != nil {
		h = cfg.MCP.InstallToolScope(doctorSessionPrefix, h, []string{"write_artifact", "read_artifact"}).(*doctorSessions)
	}
	return func(c *gin.Context) { h.serve(c, cfg) }
}

const (
	doctorSessionTTL    = 5 * time.Minute
	doctorSessionPrefix = "doctor-"
)

type doctorArtifactSession struct {
	created doctorCredentials
	timer   *time.Timer
	cleanup func() error
}

// serve provisions short-lived session credentials for the local
// doctor process. The caller then exercises the normal /mcp HTTP endpoint.
func (h *doctorSessions) serve(c *gin.Context, cfg transport.Config) {
	if !cfg.AuthorizeDoctor(c) {
		return
	}
	var store attachments.Service
	if cfg.Artifacts != nil {
		store = cfg.Artifacts()
	}
	if cfg.MCP == nil || store == nil {
		cfg.WriteError(c, apperr.New(http.StatusServiceUnavailable, artifactcodes.ArtifactServiceUnavailable, "artifact service unavailable", nil))
		return
	}

	switch c.Request.Method {
	case http.MethodPost:
		h.startDoctorArtifactSession(c, cfg, store)
	case http.MethodDelete:
		if err := h.cleanupDoctorArtifactSession(c.Param("id"), c.GetHeader("X-Grasp-Doctor-Cleanup")); err != nil {
			cfg.WriteError(c, apperr.New(http.StatusNotFound, artifactcodes.DoctorSessionNotFound, "session not found", nil))
			return
		}
		c.Status(http.StatusNoContent)
	default:
		c.Status(http.StatusMethodNotAllowed)
	}
}

func (h *doctorSessions) startDoctorArtifactSession(c *gin.Context, cfg transport.Config, store attachments.Service) {
	created := doctorCredentials{
		ID:       uuid.NewString(),
		SessionA: doctorSessionPrefix + "a-" + uuid.NewString(), TokenA: mcp.NewToken(),
		SessionB: doctorSessionPrefix + "b-" + uuid.NewString(), TokenB: mcp.NewToken(),
		CleanupToken: uuid.NewString(),
	}
	session := doctorArtifactSession{created: created, cleanup: func() error {
		cfg.MCP.ReleaseSession(created.SessionA, "doctor_cleanup")
		cfg.MCP.ReleaseSession(created.SessionB, "doctor_cleanup")
		return store.DeleteForSessions(context.Background(), created.SessionA, created.SessionB)
	}}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		cfg.WriteError(c, apperr.New(http.StatusServiceUnavailable, artifactcodes.ArtifactServiceUnavailable, "artifact service unavailable", nil))
		return
	}
	session.timer = time.AfterFunc(doctorSessionTTL, func() {
		_ = h.cleanupDoctorArtifactSession(created.ID, created.CleanupToken)
	})
	h.sessions[created.ID] = session
	h.mu.Unlock()

	c.JSON(http.StatusCreated, session.created)
}

func (h *doctorSessions) cleanupDoctorArtifactSession(id, cleanupToken string) error {
	h.mu.Lock()
	session, ok := h.sessions[id]
	if !ok || subtle.ConstantTimeCompare([]byte(cleanupToken), []byte(session.created.CleanupToken)) != 1 {
		h.mu.Unlock()
		return os.ErrNotExist
	}
	delete(h.sessions, id)
	h.closing.Add(1)
	h.mu.Unlock()
	defer h.closing.Done()

	session.timer.Stop()
	return session.cleanup()
}

// Close runs after the HTTP server drains. Wait for any timer cleanup
// already in progress before later shutdown steps close the database.
func (h *doctorSessions) Close() {
	h.mu.Lock()
	h.closed = true
	pending := make([]doctorCredentials, 0, len(h.sessions))
	for _, session := range h.sessions {
		pending = append(pending, session.created)
	}
	h.mu.Unlock()
	for _, session := range pending {
		_ = h.cleanupDoctorArtifactSession(session.ID, session.CleanupToken)
	}
	h.closing.Wait()
}

// ResolveScope authorizes the diagnostic namespaces while their session
// exists; cleanup or the session TTL ends them.
func (h *doctorSessions) ResolveScope(sessionID string) (string, bool, bool) {
	if !strings.HasPrefix(sessionID, doctorSessionPrefix) {
		return "", false, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return "", false, true
	}
	for _, session := range h.sessions {
		switch sessionID {
		case session.created.SessionA:
			return session.created.TokenA, true, true
		case session.created.SessionB:
			return session.created.TokenB, true, true
		}
	}
	return "", false, true
}

type doctorCredentials struct {
	ID           string `json:"id"`
	SessionA     string `json:"session_a"`
	TokenA       string `json:"token_a"`
	SessionB     string `json:"session_b"`
	TokenB       string `json:"token_b"`
	CleanupToken string `json:"cleanup_token"`
}
