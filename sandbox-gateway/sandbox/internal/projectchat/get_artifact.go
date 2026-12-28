package projectchat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const getArtifact = "get_artifact"

type artifactManifest struct {
	ID       string `json:"artifactId"`
	Revision int    `json:"revision"`
	Name     string `json:"name"`
	Size     int64  `json:"sizeBytes"`
	Digest   string `json:"sha256"`
}

func (m artifactManifest) key() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%s", m.ID, m.Revision, m.Digest))))
}

// Never pass through a platform-supplied path, or substitute a different
// revision. A reference is resolved by the platform on every check.
func (turn *platformTurn) resolve(ctx context.Context, req mcpRequest) (artifactManifest, bool) {
	var empty artifactManifest
	result, ok := turn.invoke(ctx, req).(json.RawMessage)
	var reply struct {
		IsError bool
		Content []struct{ Text string }
	}
	if !ok || json.Unmarshal(result, &reply) != nil || reply.IsError || len(reply.Content) != 1 {
		return empty, false
	}
	var file struct {
		artifactManifest
		Size *int64 `json:"sizeBytes"`
	}
	if json.Unmarshal([]byte(reply.Content[0].Text), &file) != nil ||
		file.Size == nil || *file.Size < 0 || *file.Size == 1<<63-1 ||
		len(file.Digest) != 64 || file.ID == "" || file.Name == "" || file.Revision <= 0 {
		return empty, false
	}
	if _, err := hex.DecodeString(file.Digest); err != nil {
		return empty, false
	}
	m := file.artifactManifest
	m.Size = *file.Size
	var call struct{ Arguments map[string]json.RawMessage }
	if json.Unmarshal(req.Params, &call) != nil {
		return empty, false
	}
	args := call.Arguments
	if len(args) == 1 {
		var ref string
        if raw, ok := args["artifact_id"]; ok {
            return m, json.Unmarshal(raw, &ref) == nil && ref == fmt.Sprintf("%s@%d", m.ID, m.Revision)
        }
        return m, json.Unmarshal(args["ref"], &ref) == nil && strings.TrimSpace(ref) != ""
	}
	var id string
	var rev int
	return m, len(args) == 2 && json.Unmarshal(args["artifact_id"], &id) == nil && id == m.ID && json.Unmarshal(args["revision"], &rev) == nil && rev == m.Revision
}

func (tools *toolCatalog) get(ctx context.Context, turn *platformTurn, req mcpRequest) any {
	if turn == nil || turn.ctx.Err() != nil || ctx.Err() != nil || tools.cache == nil {
		return nil
	}
	request, cancel := context.WithTimeout(turn.ctx, 5*time.Minute)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	m, ok := turn.resolve(request, req)
	if !ok {
		return nil
	}
	check := func() bool {
		current, allowed := turn.resolve(request, req)
		return allowed && current == m && request.Err() == nil
	}
	fetch := func(w io.Writer) error { return turn.download(request, req, m, w) }
	path, err := tools.cache.obtain(request, m, check, fetch)
	if err != nil || request.Err() != nil {
		return nil
	}
	body, _ := json.Marshal(struct {
		artifactManifest
		Path string `json:"path"`
	}{m, path})
	return map[string]any{"isError": false, "content": []map[string]string{{"type": "text", "text": string(body)}}}
}

// Reuse the same authenticated endpoint, call and turn. Never follow a
// redirect or use a URL, cookie or header supplied by a tool argument.
func (turn *platformTurn) download(ctx context.Context, req mcpRequest, m artifactManifest, w io.Writer) error {
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	post, err := http.NewRequestWithContext(ctx, http.MethodPost, turn.access.endpoint, bytes.NewReader(data))
	if err != nil {
		return err
	}
	post.Header.Set("Authorization", turn.access.authorization)
	post.Header.Set("Content-Type", "application/json")
	post.Header.Set("Accept", "application/octet-stream")
	resp, err := platformTransport.RoundTrip(post)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/octet-stream" {
		return errConfig
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h), io.LimitReader(resp.Body, m.Size+1))
	if err != nil || n != m.Size || resp.Trailer.Get("X-Grasp-Complete") != "1" || hex.EncodeToString(h.Sum(nil)) != m.Digest {
		return errConfig
	}
	return ctx.Err()
}
