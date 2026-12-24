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
	transport "github.com/cocofhu/grasp/plugins/http/artifacts"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

type doctorSessions struct {
	cfg      transport.Config
	mu       sync.Mutex
	sessions map[string]doctorArtifactSession
}

// DoctorSessions shares an installation's temporary scopes across both routes.
func DoctorSessions(cfg transport.Config) gin.HandlerFunc {
	h := &doctorSessions{cfg: cfg, sessions: make(map[string]doctorArtifactSession)}
	if cfg.MCP != nil {
		cfg.MCP.AddToolScope(h.doctorScope, []string{"write_artifact", "read_artifact"})
	}
	return h.serve
}

const (
	doctorSessionTTL    = 5 * time.Minute
	doctorSessionPrefix = "doctor-"
)

type doctorArtifactSession struct {
	created doctorCredentials
	timer   *time.Timer
}

// serve provisions short-lived session credentials for the local
// doctor process. The caller then exercises the normal /mcp HTTP endpoint.
func (h *doctorSessions) serve(c *gin.Context) {
	if !h.cfg.AuthorizeDoctor(c) {
		return
	}
	if h.cfg.MCP == nil || h.cfg.Artifacts() == nil {
		h.cfg.WriteError(c, apperr.New(http.StatusServiceUnavailable, artifactcodes.ArtifactServiceUnavailable, "artifact service unavailable", nil))
		return
	}

	switch c.Request.Method {
	case http.MethodPost:
		h.startDoctorArtifactSession(c)
	case http.MethodDelete:
		if err := h.cleanupDoctorArtifactSession(c.Param("id"), c.GetHeader("X-Grasp-Doctor-Cleanup")); err != nil {
			h.cfg.WriteError(c, apperr.New(http.StatusNotFound, artifactcodes.DoctorSessionNotFound, "session not found", nil))
			return
		}
		c.Status(http.StatusNoContent)
	default:
		c.Status(http.StatusMethodNotAllowed)
	}
}

func (h *doctorSessions) startDoctorArtifactSession(c *gin.Context) {
	id := uuid.NewString()
	session := doctorArtifactSession{
		created: doctorCredentials{
			ID:           id,
			SessionA:     doctorSessionPrefix + "a-" + uuid.NewString(),
			TokenA:       mcp.NewToken(),
			SessionB:     doctorSessionPrefix + "b-" + uuid.NewString(),
			TokenB:       mcp.NewToken(),
			CleanupToken: uuid.NewString(),
		},
	}

	h.mu.Lock()
	session.timer = time.AfterFunc(doctorSessionTTL, func() {
		_ = h.cleanupDoctorArtifactSession(id, session.created.CleanupToken)
	})
	h.sessions[id] = session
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
	h.mu.Unlock()

	if session.timer != nil {
		session.timer.Stop()
	}
	h.cfg.MCP.ReleaseSession(session.created.SessionA, "doctor_cleanup")
	h.cfg.MCP.ReleaseSession(session.created.SessionB, "doctor_cleanup")
	return h.cfg.Artifacts().DeleteForSessions(context.Background(), session.created.SessionA, session.created.SessionB)
}

// doctorScope authorizes the diagnostic namespaces while their session
// exists; cleanup or the session TTL ends them.
func (h *doctorSessions) doctorScope(sessionID string) (string, bool, bool) {
	if !strings.HasPrefix(sessionID, doctorSessionPrefix) {
		return "", false, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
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
