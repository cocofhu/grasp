package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"backend/internal/acp"
)

func (b *Bridge) permissionChooser(ctx context.Context, rpcID json.RawMessage, rawParams json.RawMessage) (string, error) {
	b.mu.Lock()
	auto := b.autoPermission
	b.mu.Unlock()
	if auto {
		return acp.DefaultPermissionForParams(rawParams)
	}
	key := acp.JSONRPCIDKey(rpcID)
	ch := make(chan string, 1)
	b.mu.Lock()
	b.permWait[key] = ch
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.permWait, key)
		b.mu.Unlock()
	}()
	b.Broadcast(map[string]any{
		"op":     "permission_request",
		"rpcId":  key,
		"params": rawParams,
	})
	log.Printf("perm %s: waiting for the user's choice rpcIdKey=%q", b.AgentLogPrefix(), key)
	select {
	case <-ctx.Done():
		log.Printf("perm %s: timed out or cancelled rpcIdKey=%q: %v", b.AgentLogPrefix(), key, ctx.Err())
		return "", ctx.Err()
	case opt := <-ch:
		log.Printf("perm %s: chosen rpcIdKey=%q optionId=%q", b.AgentLogPrefix(), key, opt)
		return opt, nil
	}
}

func (b *Bridge) ResolvePermission(rpcID, optionID string) error {
	b.mu.Lock()
	ch, ok := b.permWait[rpcID]
	b.mu.Unlock()
	if !ok {
		log.Printf("perm %s: ResolvePermission has no pending request rpcId=%q", b.AgentLogPrefix(), rpcID)
		return fmt.Errorf("unknown permission request %q", rpcID)
	}
	select {
	case ch <- optionID:
		log.Printf("perm %s: ResolvePermission delivered rpcId=%q optionId=%q", b.AgentLogPrefix(), rpcID, optionID)
		return nil
	default:
		log.Printf("perm %s: ResolvePermission channel full (submitted twice?) rpcId=%q", b.AgentLogPrefix(), rpcID)
		return fmt.Errorf("permission channel full for %q", rpcID)
	}
}
