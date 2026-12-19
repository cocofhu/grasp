package acp

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Project-backed sessions address a specific sandbox chat on every operation.
// The default route is used only by the standalone sandbox console.
type chatKey struct{}

func WithChatID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, chatKey{}, id)
}

func chatID(ctx context.Context, fallback string) string {
	if id, ok := ctx.Value(chatKey{}).(string); ok {
		return id
	}
	return fallback
}

// WithChatID selects an existing binding before opening this connection.
func (c *ACPClient) WithChatID(id string) *ACPClient {
	c.chatID = id
	return c
}

// ChatID identifies a platform chat, independent of the native CLI session.
func (c *ACPClient) ChatID() string { return c.chatID }

// WithChatID scopes both the initial WebSocket and all HTTP history pages.
func (r *EventLogReader) WithChatID(id string) *EventLogReader {
	r.chatID = id
	return r
}

func chatURL(path, id string) string {
	if id == "" {
		return path
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + "chat=" + url.QueryEscape(id)
}

// A browser login alone cannot manage or drive platform-owned chats. Bind
// the proof to the request, including its body and the process generation.
func signChat(h http.Header, password, method, uri string, body []byte) {
	mac := hmac.New(sha256.New, []byte(strings.TrimSpace(password)))
	_, _ = fmt.Fprintf(mac, "grasp-chat-v1\n%s\n%s\n%s\n", method, uri, h.Get("X-Grasp-Generation"))
	mac.Write(body)
	h.Set("X-Grasp-Chat", hex.EncodeToString(mac.Sum(nil)))
}

var safeChatID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,96}$`)

func ValidChatID(id string) bool { return safeChatID.MatchString(id) && id != defaultChatID }

// BindChat provisions one chat process. The returned generation fences off
// reconnects to a replaced process with a stale session configuration.
func (c *ACPClient) BindChat(ctx context.Context, payload []byte) error {
	response, err := c.chatBinding(ctx, http.MethodPut, payload)
	if err != nil {
		return err
	}
	c.chatGeneration = response
	return nil
}

func (c *ACPClient) ReleaseChat(ctx context.Context) error {
	_, err := c.chatBinding(ctx, http.MethodDelete, nil)
	return err
}

func (c *ACPClient) chatBinding(ctx context.Context, method string, payload []byte) (string, error) {
	if !ValidChatID(c.chatID) {
		return "", errors.New("invalid managed chat id")
	}
	resp, err := chatRequestTimeout(ctx, method, c.host, c.port, c.password, "/api/chat-bindings/"+c.chatID, payload, time.Minute)
	if err != nil {
		return "", err
	}
	defer func() { _, _ = io.Copy(io.Discard, resp.Body); _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		return "", &ChatHTTPError{StatusCode: resp.StatusCode, op: "chat binding"}
	}
	generation := resp.Header.Get("X-Grasp-Generation")
	if method == http.MethodPut && generation == "" {
		return "", errors.New("missing managed chat generation")
	}
	return generation, nil
}
