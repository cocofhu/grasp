package mcp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/cocofhu/grasp/internal/plugintest"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

type downloadStore struct {
	memStore
	opened int
}

type testFileReader struct{ *strings.Reader }

func (testFileReader) Close() error { return nil }

func (s *downloadStore) OpenFile(ctx context.Context, ref attachments.FileRef) (attachments.File, error) {
	s.opened++
	item, err := s.DescribeFile(ctx, ref)
	return attachments.File{Artifact: item, Reader: testFileReader{strings.NewReader(s.data[ref.ID])}}, err
}

func TestGetArtifactStreamRequiresCurrentRunnerGrant(t *testing.T) {
	plugintest.Requires(t, "artifact")
	store := &downloadStore{}
	if _, err := store.Save(t.Context(), "current", "doc", "text", "private bytes"); err != nil {
		t.Fatal(err)
	}
	h := newToolHost(store)
	defer h.Stop()
	caps := &grantsapi.AgentCapabilities{Tools: []string{"get_artifact"}}
	if err := h.BindPlatform(func(ctx context.Context, id, token string) (context.Context, *grantsapi.AgentCapabilities, error) {
		if id != "current" || token != "bound-turn" {
			return ctx, nil, ErrUnauthorized
		}
		return ctx, caps, nil
	}); err != nil {
		t.Fatal(err)
	}
	const rpc = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_artifact","arguments":{"artifact_id":"current|doc","revision":1}}}`
	request := func(token string, runner, stream bool, code int, allowed bool) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/mcp/sessions/current", strings.NewReader(rpc))
		if runner {
			r = r.WithContext(RunnerContext(r.Context()))
		}
		if stream {
			r.Header.Set("Accept", "application/octet-stream")
		}
		w := httptest.NewRecorder()
		before := store.opened
		h.ServeSessionHTTP(w, r, "current", token)
		if w.Code != code {
			t.Fatalf("status %d", w.Code)
		}
		if allowed {
			if w.Body.String() != "private bytes" || w.Result().Trailer.Get("X-Grasp-Complete") != "1" || store.opened != before+1 {
				t.Fatalf("invalid file stream %q", w.Body.String())
			}
		} else if store.opened != before || strings.Contains(w.Body.String(), "private bytes") || w.Header().Get("X-Grasp-Complete") != "" {
			t.Fatal("unexpected stream")
		}
	}
	request("bound-turn", true, false, 200, false)
	request("bound-turn", false, true, 200, false)
	request("expired", true, true, 401, false)
	request("bound-turn", true, true, 200, true)
	caps.Tools = nil
	request("bound-turn", true, true, 200, false)
}

func TestGetArtifactIncompleteStorageStream(t *testing.T) {
	for _, r := range []io.Reader{strings.NewReader("ab"), strings.NewReader("abcd"), io.MultiReader(strings.NewReader("abc"), iotest.ErrReader(errors.New("late read error")))} {
		w := httptest.NewRecorder()
		stream := download{w: w}
		if stream.send(r, 3) == nil || !stream.started || w.Result().Trailer.Get("X-Grasp-Complete") != "" {
			t.Fatal("marked broken stream complete")
		}
	}
}
