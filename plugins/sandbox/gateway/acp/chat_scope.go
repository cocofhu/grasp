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

	"github.com/cocofhu/grasp/link"
)

// Project-backed sessions address a specific sandbox chat on every operation.
// The default route is used only by the standalone sandbox console.
type chatKey struct{}

func WithChatID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, chatKey{}, id)
}

// WithChatID selects an existing binding before opening this connection.
func (c *ACPClient) WithChatID(id string) *ACPClient {
	c.chatID = id
	return c
}

// ChatID identifies a platform chat, independent of the native CLI session.
func (c *ACPClient) ChatID() string { return c.chatID }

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
	return c.BindChatFrom(ctx, payload, nil)
}

// BindChatFrom always submits the current signed configuration. A released
// socket to the same chat may supply its bridge login, never its turn grant.
func (c *ACPClient) BindChatFrom(ctx context.Context, payload []byte, prior *ACPClient) error {
	response, err := c.chatBinding(ctx, http.MethodPut, payload, prior)
	if err != nil {
		return err
	}
	c.chatGeneration = response
	return nil
}

func (c *ACPClient) ReleaseChat(ctx context.Context) error {
	_, err := c.chatBinding(ctx, http.MethodDelete, nil, nil)
	return err
}

func (c *ACPClient) chatBinding(ctx context.Context, method string, payload []byte, prior *ACPClient) (string, error) {
	if !ValidChatID(c.chatID) {
		return "", errors.New("invalid managed chat id")
	}
	var cookie string
	if prior.sameChatTarget(c) {
		prior.mu.Lock()
		if prior.releasedLocked() {
			cookie = prior.turnCookie
		}
		prior.mu.Unlock()
	}
	send := func(login string) (*http.Response, error) {
		return chatRequestWithCookie(ctx, method, c.host, c.port, c.password, "/api/chat-bindings/"+c.chatID, payload, time.Minute, login)
	}
	resp, err := send(cookie)
	if err == nil && cookie != "" && resp.StatusCode == http.StatusUnauthorized {
		// The auth middleware rejected this PUT before processing the body.
		// Retire the old channel. Never retry an ambiguous write or a prompt.
		_ = resp.Body.Close()
		prior.released.Store(false)
		resp, err = send("")
	}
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
	if method == http.MethodPut {
		c.reuseOffered = resp.Header.Get(link.TurnReuseHeader) == link.TurnReuseV1
	}
	return generation, nil
}
