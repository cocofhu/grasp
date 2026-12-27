package projectchat

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const registerArtifact = "register_artifact"

// The supervisor keeps a handle to the same directory the child entered.
// Neither a later checkout nor a CLI-provided CWD can redirect this handle.
func (tools *toolCatalog) bindRoot(dir *os.File, cwd string) error {
	if !tools.names[registerArtifact] {
		return nil
	}
	fd := fmt.Sprintf("/proc/self/fd/%d", dir.Fd())
	actual, err := os.Readlink(fd)
	if err != nil || actual != cwd {
		return errConfig
	}
	tools.cwd = cwd
	tools.root, err = os.OpenRoot(fd)
	return err
}

func (tools *toolCatalog) closeRoot() {
	if tools != nil && tools.root != nil {
		_ = tools.root.Close()
	}
}

type localArtifact struct {
	path, name, operation string
}

func (tools *toolCatalog) artifactArgs(params json.RawMessage) (localArtifact, bool) {
	var call struct{ Arguments map[string]any }
	var in localArtifact
	if json.Unmarshal(params, &call) != nil {
		return in, false
	}
	for key, value := range call.Arguments {
		v, ok := value.(string)
		if !ok || strings.TrimSpace(v) == "" || strings.ContainsRune(v, 0) {
			return in, false
		}
		switch key {
		case "path":
			in.path = v
		case "operation_id":
			in.operation = v
		case "name":
			in.name = v
		default:
			return in, false
		}
	}
	if in.operation == "" || !validName(in.path) && !filepath.IsAbs(in.path) {
		return in, false
	}
	if filepath.IsAbs(in.path) {
		if filepath.Clean(in.path) != in.path {
			return in, false
		}
		rel, err := filepath.Rel(tools.cwd, in.path)
		if err != nil || !validName(rel) {
			return in, false
		}
		in.path = rel
	}
	if in.name == "" {
		in.name = filepath.Base(in.path)
	}
	return in, filepath.Base(in.name) == in.name && !strings.ContainsAny(in.name, "\\\r\n")
}

func artifactError(message string) any {
	return map[string]any{"isError": true, "content": []map[string]string{{"type": "text", "text": "register_artifact failed: " + message}}}
}

// Hash and stream from the same descriptor. A short read, mutation between
// passes, or interrupted request cannot produce a verified revision.
func (tools *toolCatalog) register(ctx context.Context, turn *platformTurn, req mcpRequest) any {
	if turn == nil || turn.ctx.Err() != nil || tools.root == nil || tools.maxBytes <= 0 {
		return nil
	}
	in, ok := tools.artifactArgs(req.Params)
	if !ok {
		return artifactError("expected path, operation_id and an optional file name")
	}
	// Never block on a FIFO. OpenRoot confines every component, including links.
	file, err := tools.root.OpenFile(in.path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return artifactError("file unavailable in this workspace")
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return artifactError("expected a regular file")
	}
	if info.Size() > tools.maxBytes {
		return artifactError("file exceeds size limit")
	}
	requestCtx, cancel := context.WithTimeout(turn.ctx, 5*time.Minute)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	stopRead := context.AfterFunc(requestCtx, func() { _ = file.Close() })
	defer stopRead()
	hash := sha256.New()
	if n, err := io.Copy(hash, io.LimitReader(file, info.Size()+1)); err != nil || n != info.Size() {
		return artifactError("file changed or could not be read")
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	post, err := turn.fileRequest(requestCtx, req, in, file, info.Size(), digest)
	if err != nil {
		return artifactError("invalid upload metadata")
	}
	result := turn.roundTrip(post, req.ID)
	return checkedReceipt(result, in.name, info.Size(), digest)
}

func (turn *platformTurn) fileRequest(ctx context.Context, req mcpRequest, in localArtifact, file *os.File, size int64, digest string) (*http.Request, error) {
	// No user path, inline file bytes or arbitrary caller metadata leaves the Runner.
	req.Params, _ = json.Marshal(map[string]any{"name": registerArtifact, "arguments": map[string]string{"name": in.name, "operation_id": in.operation, "sha256": digest}})
	data, err := json.Marshal(req)
	if err != nil || base64.RawURLEncoding.EncodedLen(len(data)) > 8192 {
		return nil, errConfig
	}
	var body io.Reader = http.NoBody
	if size > 0 {
		body = io.NewSectionReader(file, 0, size)
	}
	post, err := http.NewRequestWithContext(ctx, http.MethodPost, turn.access.endpoint, body)
	if err != nil {
		return nil, err
	}
	post.ContentLength = size
	post.Header.Set("Content-Type", "application/octet-stream")
	post.Header.Set("X-Grasp-Artifact", base64.RawURLEncoding.EncodeToString(data))
	return post, nil
}

func checkedReceipt(result json.RawMessage, name string, size int64, digest string) any {
	var reply struct {
		IsError bool
		Content []struct{ Text string }
	}
	if json.Unmarshal(result, &reply) != nil || len(reply.Content) != 1 {
		return nil
	}
	if reply.IsError {
		return result
	}
	var file struct {
		ArtifactID, Name, SHA256 string
		Revision                 int
		SizeBytes                *int64
	}
	if json.Unmarshal([]byte(reply.Content[0].Text), &file) != nil || file.ArtifactID == "" || file.Revision <= 0 || file.Name != name || file.SizeBytes == nil || *file.SizeBytes != size || file.SHA256 != digest {
		return nil
	}
	return result
}
