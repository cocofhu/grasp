package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// DesktopStatus is the sandbox GET /api/desktop/status body.
type DesktopStatus struct {
	Mode           string   `json:"mode"`
	ShellReady     bool     `json:"shellReady"`
	AgentActive    bool     `json:"agentActive"`
	Holder         string   `json:"holder"`
	ExpiresAt      string   `json:"expiresAt,omitempty"`
	FallbackReason string   `json:"fallbackReason,omitempty"`
	Apps           []string `json:"apps"`
}

// GetDesktopStatus reads the runtime desktop status.
func GetDesktopStatus(ctx context.Context, host string, port int, password string) (DesktopStatus, error) {
	resp, err := chatRequest(ctx, http.MethodGet, host, port, password, "/api/desktop/status", nil)
	if err != nil {
		return DesktopStatus{}, err
	}
	return decodeDesktop(resp, "desktop status")
}

// SetDesktopControl takes (holder=user) or returns (holder=agent) control
// for one viewer.
func SetDesktopControl(ctx context.Context, host string, port int, password, holder, client string) (DesktopStatus, error) {
	body, _ := json.Marshal(map[string]string{"holder": holder, "client": client})
	resp, err := chatRequest(ctx, http.MethodPut, host, port, password, "/api/desktop/control", body)
	if err != nil {
		return DesktopStatus{}, err
	}
	return decodeDesktop(resp, "desktop control")
}

// SetDesktopClipboard replaces the sandbox desktop's text clipboard.
func (s *BridgeSession) SetDesktopClipboard(ctx context.Context, host string, port int, password, text string) (DesktopClipboardState, error) {
	body, _ := json.Marshal(map[string]string{"text": text})
	resp, err := s.request(ctx, bridgeTarget{host, port, password}, http.MethodPut, "/api/desktop/clipboard", body)
	if err != nil {
		return DesktopClipboardState{}, err
	}
	return decodeClipboardState(resp, "desktop clipboard")
}

// DesktopClipboardState identifies a sandbox clipboard update without reading its contents.
type DesktopClipboardState struct {
	Generation string `json:"generation"`
	Revision   uint64 `json:"revision"`
	Owned      bool   `json:"owned"`
}

// GetDesktopClipboardState waits briefly for a change when after is supplied.
func (s *BridgeSession) GetDesktopClipboardState(ctx context.Context, host string, port int, password string, after DesktopClipboardState) (DesktopClipboardState, error) {
	path := "/api/desktop/clipboard"
	if after.Generation != "" {
		path += "?after=" + url.QueryEscape(after.Generation+":"+strconv.FormatUint(after.Revision, 10))
	}
	resp, err := s.request(ctx, bridgeTarget{host, port, password}, http.MethodGet, path, nil)
	if err != nil {
		return DesktopClipboardState{}, err
	}
	return decodeClipboardState(resp, "desktop clipboard state")
}

func decodeClipboardState(resp *http.Response, op string) (DesktopClipboardState, error) {
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return DesktopClipboardState{}, &ChatHTTPError{op: op, StatusCode: resp.StatusCode}
	}
	var state DesktopClipboardState
	err := json.NewDecoder(io.LimitReader(resp.Body, 1024)).Decode(&state)
	if err == nil && state.Generation == "" {
		return DesktopClipboardState{}, fmt.Errorf("%s: missing clipboard generation", op)
	}
	return state, err
}

func decodeDesktop(resp *http.Response, op string) (DesktopStatus, error) {
	defer func() { _, _ = io.Copy(io.Discard, resp.Body); _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return DesktopStatus{}, &ChatHTTPError{op: op, StatusCode: resp.StatusCode}
	}
	var st DesktopStatus
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&st); err != nil {
		return DesktopStatus{}, fmt.Errorf("%s: %w", op, err)
	}
	if st.Apps == nil {
		st.Apps = []string{}
	}
	return st, nil
}
