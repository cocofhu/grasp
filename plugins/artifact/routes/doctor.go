package routes

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	artifactcodes "github.com/cocofhu/grasp/plugins/artifact/api/errcodes"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

type doctorSessions struct {
	mu       sync.Mutex
	sessions map[string]*doctorArtifactSession
	closed   bool
}

// Both routes and repeated mounts share the installation's temporary scopes.
func (in Inputs) doctorHandler(authorize func(*gin.Context) bool, writeError func(*gin.Context, error)) gin.HandlerFunc {
	h := &doctorSessions{sessions: make(map[string]*doctorArtifactSession)}
	if in.MCP != nil {
		h = in.MCP.InstallToolScope(doctorSessionPrefix, h, []string{"get_artifact"}).(*doctorSessions)
	}
	return func(c *gin.Context) {
		if authorize(c) {
			h.serve(c, in, writeError)
		}
	}
}

const (
	doctorSessionTTL    = 5 * time.Minute
	doctorSessionPrefix = "doctor-"
)

var errDoctorNotFound = errors.New("doctor session not found")

type doctorArtifactSession struct {
	revoked   bool
	active    sync.WaitGroup
	cleanupMu sync.Mutex
	created   doctorCredentials
	timer     *time.Timer
	cleanup   func() error
}

// serve provisions short-lived session credentials for the local
// doctor process. The caller then exercises the normal /mcp HTTP endpoint.
func (h *doctorSessions) serve(c *gin.Context, in Inputs, writeError func(*gin.Context, error)) {
	if in.MCP == nil || in.Service == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, artifactcodes.ArtifactServiceUnavailable, "artifact service unavailable", nil))
		return
	}

	switch c.Request.Method {
	case http.MethodPost:
		h.startDoctorArtifactSession(c, in, writeError)
	case http.MethodDelete:
		err := h.cleanupDoctorArtifactSession(c.Param("id"), c.GetHeader("X-Grasp-Doctor-Cleanup"))
		switch {
		case errors.Is(err, errDoctorNotFound):
			writeError(c, apperr.New(http.StatusNotFound, artifactcodes.DoctorSessionNotFound, "session not found", nil))
		case err != nil:
			writeError(c, apperr.Wrap(err, http.StatusServiceUnavailable, artifactcodes.ArtifactServiceUnavailable, "artifact service unavailable", nil))
		default:
			c.Status(http.StatusNoContent)
		}
	default:
		c.Status(http.StatusMethodNotAllowed)
	}
}

func (h *doctorSessions) startDoctorArtifactSession(c *gin.Context, in Inputs, writeError func(*gin.Context, error)) {
	created := doctorCredentials{
		ID:       uuid.NewString(),
		SessionA: doctorSessionPrefix + "a-" + uuid.NewString(), TokenA: mcp.NewToken(),
		SessionB: doctorSessionPrefix + "b-" + uuid.NewString(), TokenB: mcp.NewToken(),
		CleanupToken: uuid.NewString(),
	}
	session := &doctorArtifactSession{created: created, cleanup: func() error {
		in.MCP.ReleaseSession(created.SessionA, "doctor_cleanup")
		in.MCP.ReleaseSession(created.SessionB, "doctor_cleanup")
		return in.Service.DeleteForSessions(context.Background(), created.SessionA, created.SessionB)
	}}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		writeError(c, apperr.New(http.StatusServiceUnavailable, artifactcodes.ArtifactServiceUnavailable, "artifact service unavailable", nil))
		return
	}
	// Diagnostics own only a fixed probe. They cannot register caller bytes
	// or substitute their credentials for a live Chat.
	probe, err := in.Service.SaveFile(c.Request.Context(), created.SessionA, "probe.txt", strings.NewReader("grasp-doctor"))
	if err != nil {
		h.mu.Unlock()
		writeError(c, apperr.Wrap(err, http.StatusServiceUnavailable, artifactcodes.ArtifactServiceUnavailable, "artifact probe unavailable", nil))
		return
	}
	session.timer = time.AfterFunc(doctorSessionTTL, func() {
		_ = h.cleanupDoctorArtifactSession(created.ID, created.CleanupToken)
	})
	h.sessions[created.ID] = session
	h.mu.Unlock()

	c.Header("X-Grasp-Doctor-Artifact", probe.ID)
	c.JSON(http.StatusCreated, session.created)
}

func (h *doctorSessions) cleanupDoctorArtifactSession(id, cleanupToken string) error {
	h.mu.Lock()
	session, ok := h.sessions[id]
	if !ok || subtle.ConstantTimeCompare([]byte(cleanupToken), []byte(session.created.CleanupToken)) != 1 {
		h.mu.Unlock()
		return errDoctorNotFound
	}
	// Revocation and admission use the same mutex. Once revoked there
	// can be no new Add, even if the backing store needs several retries.
	session.revoked = true
	h.mu.Unlock()

	session.cleanupMu.Lock()
	defer session.cleanupMu.Unlock()
	h.mu.Lock()
	if h.sessions[id] != session {
		h.mu.Unlock()
		return errDoctorNotFound
	}
	session.timer.Stop()
	h.mu.Unlock()

	session.active.Wait()
	err := session.cleanup()
	h.mu.Lock()
	defer h.mu.Unlock()
	if err == nil {
		delete(h.sessions, id)
	} else if !h.closed {
		session.timer.Reset(doctorSessionTTL)
	}
	return err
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
}

// ResolveScope keeps the reserved namespace even after revocation.
func (h *doctorSessions) ResolveScope(sessionID string) (string, bool, bool) {
	if !strings.HasPrefix(sessionID, doctorSessionPrefix) {
		return "", false, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	session, token := h.liveSessionLocked(sessionID)
	return token, session != nil, true
}

// AcquireScope prevents cleanup while a diagnostic read is in flight.
func (h *doctorSessions) AcquireScope(sessionID string) (func(), bool) {
	if !strings.HasPrefix(sessionID, doctorSessionPrefix) {
		return nil, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	session, _ := h.liveSessionLocked(sessionID)
	if session == nil {
		return nil, true
	}
	session.active.Add(1)
	return session.active.Done, true
}

func (h *doctorSessions) liveSessionLocked(sessionID string) (*doctorArtifactSession, string) {
	if h.closed {
		return nil, ""
	}
	for _, session := range h.sessions {
		if session.revoked {
			continue
		}
		switch sessionID {
		case session.created.SessionA:
			return session, session.created.TokenA
		case session.created.SessionB:
			return session, session.created.TokenB
		}
	}
	return nil, ""
}

type doctorCredentials struct {
	ID           string `json:"id"`
	SessionA     string `json:"session_a"`
	TokenA       string `json:"token_a"`
	SessionB     string `json:"session_b"`
	TokenB       string `json:"token_b"`
	CleanupToken string `json:"cleanup_token"`
}
