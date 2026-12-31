package acp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// chatHTTPTimeout bounds one bridge request.
var chatHTTPTimeout = 15 * time.Second

func chatRequest(ctx context.Context, method, host string, port int, password, path string, body []byte) (*http.Response, error) {
	return chatRequestWithCookie(ctx, method, host, port, password, path, body, chatHTTPTimeout, "")
}

func chatRequestWithCookie(ctx context.Context, method, host string, port int, password, path string, body []byte, timeout time.Duration, cookie string) (*http.Response, error) {
	if host == "" {
		host = "127.0.0.1"
	}
	if cookie == "" {
		var err error
		cookie, err = bridgeLogin(ctx, host, port, password)
		if err != nil {
			return nil, err
		}
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://%s:%d%s", host, port, path), rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	signChat(req.Header, password, method, path, body)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	if timeout <= 0 {
		timeout = chatHTTPTimeout
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	return resp, nil
}
