package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const defaultChatID = "default"

type ChatModelOption struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Vendor           string   `json:"vendor,omitempty"`
	Unavailable      bool     `json:"unavailable,omitempty"`
	ReasoningEfforts []string `json:"reasoningEfforts,omitempty"`
	ServiceTiers     []string `json:"serviceTiers,omitempty"`
}

// ChatModelSettings contains one chat's explicit model and the configured options.
type ChatModelSettings struct {
	Models           []ChatModelOption `json:"models"`
	Configured       bool              `json:"configured"`
	Default          string            `json:"default"`
	Selected         string            `json:"selected"`
	ReasoningEffort  *string           `json:"reasoningEffort"`
	ReasoningEfforts []string          `json:"reasoningEfforts"`
	ServiceTier      *string           `json:"serviceTier"`
	ServiceTiers     []string          `json:"serviceTiers"`
}

// ChatHTTPError is a non-OK status from the bridge or the proxy in front of
// it. A paused or vanished guest typically surfaces as 502/503/504.
type ChatHTTPError struct {
	StatusCode int
	op         string
}

func (e *ChatHTTPError) Error() string { return fmt.Sprintf("%s: status %d", e.op, e.StatusCode) }

func GetChatModelSettings(ctx context.Context, host string, port int, password string) (ChatModelSettings, error) {
	id, _ := ctx.Value(chatKey{}).(string)
	if !ValidChatID(id) {
		return ChatModelSettings{}, fmt.Errorf("get chat settings: missing or invalid chat ID")
	}
	resp, err := chatRequest(ctx, http.MethodGet, host, port, password, chatURL("/api/models", id), nil)
	if err != nil {
		return ChatModelSettings{}, err
	}
	defer func() { _, _ = io.Copy(io.Discard, resp.Body); _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return ChatModelSettings{}, &ChatHTTPError{StatusCode: resp.StatusCode, op: "get chat settings"}
	}
	var settings ChatModelSettings
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&settings); err != nil {
		return ChatModelSettings{}, fmt.Errorf("get chat settings: %w", err)
	}
	settings.Selected = strings.TrimSpace(settings.Selected)
	if settings.ReasoningEffort != nil {
		value := strings.TrimSpace(*settings.ReasoningEffort)
		settings.ReasoningEffort = &value
	}
	if settings.ServiceTier != nil {
		value := strings.TrimSpace(*settings.ServiceTier)
		settings.ServiceTier = &value
	}
	return settings, nil
}
