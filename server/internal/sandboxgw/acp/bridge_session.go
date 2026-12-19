package acp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

type bridgeTarget struct {
	host     string
	port     int
	password string
}

// BridgeSession reuses a viewer's login while the sandbox address and secret match.
type BridgeSession struct {
	mu     sync.Mutex
	target bridgeTarget
	cookie string
}

func (s *BridgeSession) sessionCookie(ctx context.Context, target bridgeTarget, rejected string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.target == target && s.cookie != "" {
		if s.cookie != rejected {
			return s.cookie, nil
		}
		s.cookie = ""
	}
	cookie, err := bridgeLogin(ctx, target.host, target.port, target.password)
	if err != nil {
		return "", err
	}
	s.target, s.cookie = target, cookie
	return cookie, nil
}

var bridgeHTTPClient = &http.Client{Timeout: 15 * time.Second}

func (s *BridgeSession) request(ctx context.Context, target bridgeTarget, method, path string, body []byte) (*http.Response, error) {
	if target.host == "" {
		target.host = "127.0.0.1"
	}
	url := fmt.Sprintf("http://%s:%d%s", target.host, target.port, path)
	rejected := ""
	for {
		cookie, err := s.sessionCookie(ctx, target, rejected)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Cookie", cookie)
		if req.URL.Query().Has("chat") {
			signChat(req.Header, target.password, method, path, body)
		}
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := bridgeHTTPClient.Do(req)
		if err != nil || resp.StatusCode != http.StatusUnauthorized || rejected != "" {
			return resp, err
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		rejected = cookie
	}
}
