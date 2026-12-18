package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const defaultChatID = "default"

// chatModelTimeout bounds POST /api/model. The bridge restarts the coding
// agent before it answers, which is slower than a plain chat-list call.
const chatModelTimeout = 2 * time.Minute

type ChatModelOption struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Vendor           string   `json:"vendor,omitempty"`
	Unavailable      bool     `json:"unavailable,omitempty"`
	ReasoningEfforts []string `json:"reasoningEfforts,omitempty"`
	ServiceTiers     []string `json:"serviceTiers,omitempty"`
}

// ChatModelSettings contains one chat's explicit model and the configured options.
// Nil settings identify an older runtime that does not expose that capability.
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
	resp, err := chatRequest(ctx, http.MethodGet, host, port, password, chatURL("/api/models", chatID(ctx, defaultChatID)), nil)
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

// SetChatModel selects the scoped chat's model and restarts that chat's
// coding agent. Empty restores the primary model. The caller must not invoke
// this while a turn is still generating. resumed reports that the restarted
// agent continues its native conversation.
func SetChatModel(ctx context.Context, host string, port int, password, model string) (resumed bool, err error) {
	return setChatSettings(ctx, host, port, password, map[string]any{"model": strings.TrimSpace(model)})
}

// SetChatModelSettings applies the settings through one runtime restart.
// A nil tier preserves the chat's current speed tier.
func SetChatModelSettings(ctx context.Context, host string, port int, password, model, effort string, tier *string) (resumed bool, err error) {
	settings := map[string]any{"model": strings.TrimSpace(model), "reasoningEffort": strings.TrimSpace(effort)}
	if tier != nil {
		settings["serviceTier"] = strings.TrimSpace(*tier)
	}
	return setChatSettings(ctx, host, port, password, settings)
}

// setChatSettings posts the settings. A runtime that predates native resume
// omits "resumed", which reads as a fresh conversation; an unreadable answer
// is an error, since the agent may have resumed either way.
func setChatSettings(ctx context.Context, host string, port int, password string, settings map[string]any) (bool, error) {
	body, err := json.Marshal(settings)
	if err != nil {
		return false, err
	}
	resp, err := chatRequestTimeout(ctx, http.MethodPost, host, port, password, chatURL("/api/model", chatID(ctx, defaultChatID)), body, chatModelTimeout)
	if err != nil {
		return false, err
	}
	defer func() { _, _ = io.Copy(io.Discard, resp.Body); _ = resp.Body.Close() }()
	var info struct {
		Error   string `json:"error"`
		Resumed bool   `json:"resumed"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&info)
	if resp.StatusCode == http.StatusOK {
		if decodeErr != nil {
			return false, fmt.Errorf("set chat model: unreadable response: %w", decodeErr)
		}
		return info.Resumed, nil
	}
	if strings.TrimSpace(info.Error) == "" || resp.StatusCode >= http.StatusBadGateway {
		return false, &ChatHTTPError{StatusCode: resp.StatusCode, op: "set chat model"}
	}
	return false, fmt.Errorf("set chat model: %s", strings.TrimSpace(info.Error))
}
