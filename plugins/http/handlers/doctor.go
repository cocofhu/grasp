package handlers

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	httpcodes "github.com/cocofhu/grasp/plugins/http/api/errcodes"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

const (
	doctorSessionTTL    = 5 * time.Minute
	doctorSessionPrefix = "doctor-"
)

type doctorArtifactSession struct {
	created doctorCredentials
	timer   *time.Timer
}

// DoctorArtifactSession provisions short-lived session credentials for the local
// doctor process. The caller then exercises the normal /mcp HTTP endpoint.
func (h *Handlers) DoctorArtifactSession(c *gin.Context) {
	if !isLoopbackRequest(c.Request) || !validDoctorToken(c.GetHeader("Authorization")) {
		writeError(c, errAuthenticationRequired)
		return
	}
	if h.MCP == nil || h.Arts == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, httpcodes.ArtifactServiceUnavailable, "artifact service unavailable", nil))
		return
	}

	switch c.Request.Method {
	case http.MethodPost:
		h.startDoctorArtifactSession(c)
	case http.MethodDelete:
		if err := h.cleanupDoctorArtifactSession(c.Param("id"), c.GetHeader("X-Grasp-Doctor-Cleanup")); err != nil {
			writeError(c, apperr.New(http.StatusNotFound, httpcodes.DoctorSessionNotFound, "session not found", nil))
			return
		}
		c.Status(http.StatusNoContent)
	default:
		c.Status(http.StatusMethodNotAllowed)
	}
}

// DoctorSandbox provisions a short-lived sandbox through the product manager.
// It exists only for the local doctor and is protected by the same loopback
// token as the artifact diagnostic endpoint.
func (h *Handlers) DoctorSandbox(c *gin.Context) {
	if !isLoopbackRequest(c.Request) || !validDoctorToken(c.GetHeader("Authorization")) {
		writeError(c, errAuthenticationRequired)
		return
	}
	if h.Sbx == nil || h.Sbx.Manager() == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, projectscodes.SandboxServiceUnavailable, "sandbox service unavailable", nil))
		return
	}

	switch c.Request.Method {
	case http.MethodPost:
		password := uuid.NewString()
		sb, err := h.Sbx.Manager().Create(c.Request.Context(), gateway.Spec{
			Env:    map[string]string{gateway.BridgePasswordEnv: password},
			Labels: map[string]string{"grasp.doctor": "true"},
		})
		if err != nil {
			writeErrorStatus(c, http.StatusBadGateway, err)
			return
		}
		c.JSON(http.StatusCreated, sandboxapi.DoctorSandboxCreated{ID: sb.ID})
	case http.MethodDelete:
		id := strings.TrimSpace(c.Param("id"))
		if id == "" {
			writeError(c, apperr.New(http.StatusBadRequest, sandboxcodes.SandboxIDRequired, "sandbox id is required", nil))
			return
		}
		cleanupCtx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
		defer cancel()
		if err := h.Sbx.Manager().DestroyByName(cleanupCtx, id); err != nil {
			writeErrorStatus(c, http.StatusBadGateway, err)
			return
		}
		c.Status(http.StatusNoContent)
	default:
		c.Status(http.StatusMethodNotAllowed)
	}
}

func (h *Handlers) startDoctorArtifactSession(c *gin.Context) {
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
	h.doctorScopeOnce.Do(func() { h.MCP.AddScopeSource(h.doctorScope) })

	h.doctorMu.Lock()
	if h.doctorSessions == nil {
		h.doctorSessions = make(map[string]doctorArtifactSession)
	}
	h.doctorSessions[id] = session
	h.doctorMu.Unlock()

	session.timer = time.AfterFunc(doctorSessionTTL, func() {
		_ = h.cleanupDoctorArtifactSession(id, session.created.CleanupToken)
	})
	h.doctorMu.Lock()
	if current, ok := h.doctorSessions[id]; ok {
		current.timer = session.timer
		h.doctorSessions[id] = current
	}
	h.doctorMu.Unlock()

	c.JSON(http.StatusCreated, session.created)
}

func (h *Handlers) cleanupDoctorArtifactSession(id, cleanupToken string) error {
	h.doctorMu.Lock()
	session, ok := h.doctorSessions[id]
	if !ok || subtle.ConstantTimeCompare([]byte(cleanupToken), []byte(session.created.CleanupToken)) != 1 {
		h.doctorMu.Unlock()
		return os.ErrNotExist
	}
	delete(h.doctorSessions, id)
	h.doctorMu.Unlock()

	if session.timer != nil {
		session.timer.Stop()
	}
	h.MCP.ReleaseSession(session.created.SessionA, "doctor_cleanup")
	h.MCP.ReleaseSession(session.created.SessionB, "doctor_cleanup")
	return h.Arts.DeleteForSessions(context.Background(), session.created.SessionA, session.created.SessionB)
}

// doctorScope authorizes the diagnostic namespaces while their session
// exists; cleanup or the session TTL ends them.
func (h *Handlers) doctorScope(sessionID string) (string, bool, bool) {
	if !strings.HasPrefix(sessionID, doctorSessionPrefix) {
		return "", false, false
	}
	h.doctorMu.Lock()
	defer h.doctorMu.Unlock()
	for _, session := range h.doctorSessions {
		switch sessionID {
		case session.created.SessionA:
			return session.created.TokenA, true, true
		case session.created.SessionB:
			return session.created.TokenB, true, true
		}
	}
	return "", false, true
}

// WithDoctorSessions gives live local diagnostics only the two artifact
// operations they exercise. Scope authentication still checks each token.
func (h *Handlers) WithDoctorSessions(next mcp.SessionSource) mcp.SessionSource {
	return func(id string) (*grants.AgentCapabilities, bool) {
		_, live, owned := h.doctorScope(id)
		if !owned {
			return next(id)
		}
		if !live {
			return nil, false
		}
		return &grants.AgentCapabilities{Tools: []string{"write_artifact", "read_artifact"}}, true
	}
}

func validDoctorToken(header string) bool {
	want := os.Getenv("GRASP_DOCTOR_TOKEN")
	got := bearer(header)
	return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func isLoopbackRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

type doctorCredentials struct {
	ID           string `json:"id"`
	SessionA     string `json:"session_a"`
	TokenA       string `json:"token_a"`
	SessionB     string `json:"session_b"`
	TokenB       string `json:"token_b"`
	CleanupToken string `json:"cleanup_token"`
}
