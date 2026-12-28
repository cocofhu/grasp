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

const (
	registerArtifact = "register_artifact"
	sendArtifact     = "send_artifact"
)

// The supervisor keeps a handle to the same directory the child entered.
// Neither a later checkout nor a CLI-provided CWD can redirect this handle.
func (tools *toolCatalog) bindRoot(dir *os.File, cwd string) error {
	if !tools.names[registerArtifact] && !tools.names[sendArtifact] {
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
	path, name, operation, caption string
}

func (tools *toolCatalog) artifactArgs(tool string, args map[string]json.RawMessage) (localArtifact, bool) {
	var in localArtifact
	for key, raw := range args {
		var v string
		if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &v) != nil || strings.ContainsRune(v, 0) {
			return in, false
		}
		if key == "caption" && tool == sendArtifact {
			in.caption = v
			continue
		}
		if strings.TrimSpace(v) == "" {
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
	if filepath.IsAbs(in.path) {
		if filepath.Clean(in.path) != in.path {
			return in, false
		}
		rel, err := filepath.Rel(tools.cwd, in.path)
		if err != nil {
			return in, false
		}
		in.path = rel
	} else if tool == sendArtifact {
		// Accept a single leading ./ without cleaning traversal or treating
		// the remainder as an absolute path.
		in.path = strings.TrimPrefix(in.path, "./")
	}
	if in.operation == "" || !validName(in.path) {
		return in, false
	}
	if in.name == "" {
		in.name = filepath.Base(in.path)
	}
	return in, filepath.Base(in.name) == in.name && !strings.ContainsAny(in.name, "\\\r\n")
}

func artifactError(tool, message string) any {
	return map[string]any{"isError": true, "content": []map[string]string{{"type": "text", "text": tool + " failed: " + message}}}
}

// Hash and stream from the same descriptor. A short read, mutation between
// passes, or interrupted request cannot produce a verified revision.
func (tools *toolCatalog) upload(ctx context.Context, turn *platformTurn, req mcpRequest, tool string, args map[string]json.RawMessage) any {
	if turn == nil || turn.ctx.Err() != nil || tools.root == nil || tools.maxBytes <= 0 {
		return nil
	}
	in, ok := tools.artifactArgs(tool, args)
	if !ok {
		return artifactError(tool, "expected a workspace path and operation_id without an artifact ID or revision")
	}
	// Never block on a FIFO. OpenRoot confines every component, including links.
	file, err := tools.root.OpenFile(in.path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return artifactError(tool, "file unavailable in this workspace")
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return artifactError(tool, "expected a regular file")
	}
	if info.Size() > tools.maxBytes {
		return artifactError(tool, "file exceeds size limit")
	}
	requestCtx, cancel := context.WithTimeout(turn.ctx, 5*time.Minute)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	stopRead := context.AfterFunc(requestCtx, func() { _ = file.Close() })
	defer stopRead()
	hash := sha256.New()
	if n, err := io.Copy(hash, io.LimitReader(file, info.Size()+1)); err != nil || n != info.Size() {
		return artifactError(tool, "file changed or could not be read")
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	// Queue retries for the same operation at its single originating Runner.
	// Every attempt still goes through live authorization and durable receipts.
	done := make(chan struct{})
	for {
		wait, busy := tools.uploads.LoadOrStore(in.operation, done)
		if !busy {
			break
		}
		select {
		case <-requestCtx.Done():
			return nil
		case <-wait.(chan struct{}):
		}
	}
	defer close(done)
	defer tools.uploads.Delete(in.operation)
	post, err := turn.fileRequest(requestCtx, req, tool, in, file, info.Size(), digest)
	if err != nil {
		return artifactError(tool, "invalid upload metadata")
	}
	result := turn.roundTrip(post, req.ID)
	return checkedReceipt(result, in.name, info.Size(), digest)
}

func (turn *platformTurn) fileRequest(ctx context.Context, req mcpRequest, tool string, in localArtifact, file *os.File, size int64, digest string) (*http.Request, error) {
	// No user path, inline file bytes or arbitrary caller metadata leaves the Runner.
	args := map[string]string{"name": in.name, "operation_id": in.operation, "sha256": digest}
	if tool == sendArtifact {
		args["caption"] = in.caption
	}
	req.Params, _ = json.Marshal(map[string]any{"name": tool, "arguments": args})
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
	if size > 0 {
		post.Header.Set("Expect", "100-continue")
	}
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
