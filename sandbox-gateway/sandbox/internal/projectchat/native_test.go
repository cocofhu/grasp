package projectchat

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"backend/internal/provider"

	"github.com/cocofhu/grasp/link"
)

func TestWorkerNativeCallsAreScopedToOnePrompt(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var calls atomic.Int32
	started, revoked := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req mcpRequest
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("invalid request")
			return
		}
		calls.Add(1)
		switch r.Header.Get("Authorization") {
		case "Bearer first":
			close(started)
			select {
			case <-r.Context().Done():
				close(revoked)
			case <-ctx.Done():
				t.Error("request survived revocation")
			}
		case "Bearer second":
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"content":[]}}`, req.ID)
		default:
			t.Error("unexpected authorization")
		}
	}))
	defer server.Close()
	var slot platformSlot
	stop, err := slot.listen(os.Getpid(), historyCatalog(t))
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	defer slot.clear()
	start := func(epoch int64, name string) (provider.PlatformCall, func()) {
		t.Helper()
		op := link.TurnOperation(name)
		if !slot.bindGrant(turnAccess{operation: op, epoch: epoch, endpoint: server.URL, authorization: "Bearer " + name}) {
			t.Fatal("could not bind grant")
		}
		conn, err := net.DialUnix("unix", nil, workerAddress(os.Getpid()))
		if err != nil {
			t.Fatal(err)
		}
		call, finish := openPlatformTurn(ctx, conn, op, true)
		if call == nil {
			t.Fatal("could not activate grant")
		}
		return call, finish
	}
	first, finish := start(1, "first")
	result := make(chan json.RawMessage, 1)
	go func() { result <- first("get_history", json.RawMessage("{}")) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("missing request")
	}
	finish()
	select {
	case <-revoked:
	case <-ctx.Done():
		t.Fatal("did not cancel request")
	}
	second, end := start(2, "second")
	if <-result != nil || first("get_history", json.RawMessage("{}")) != nil {
		t.Fatal("expired callback returned a result")
	}
	if reply := openPeer(t)(historyCall); reply.Result != nil || reply.Error == nil {
		t.Fatal("stdio used a native-only grant")
	}
	if second("unlisted", json.RawMessage("{}")) != nil || second("get_history", json.RawMessage("{}")) == nil || calls.Load() != 2 {
		t.Fatal("incorrect catalog or prompt binding")
	}
	end()
	if slot.pin() != nil || second("get_history", nil) != nil || calls.Load() != 2 {
		t.Fatal("grant was not revoked at prompt completion")
	}
}

func TestConcurrentNativeCallsKeepTheirOwnReplies(t *testing.T) {
	worker, runner := net.Pipe()
	defer func() { _ = runner.Close() }()
	call, done := nativeCalls(t.Context(), worker)
	results := make(chan bool, 2)
	for _, name := range []string{"a", "b"} {
		go func() { results <- string(call(name, nil)) == `"`+name+`"` }()
	}
	dec := json.NewDecoder(runner)
	var requests [2]mcpRequest
	for i := range requests {
		if err := dec.Decode(&requests[i]); err != nil {
			t.Fatal(err)
		}
	}
	for _, i := range []int{1, 0} {
		var params struct{ Name string }
		if json.Unmarshal(requests[i].Params, &params) != nil {
			t.Fatal("bad params")
		}
		if _, err := io.WriteString(runner, fmt.Sprintf(`{"id":%s,"result":%q}`, requests[i].ID, params.Name)); err != nil {
			t.Fatal(err)
		}
	}
	if !<-results || !<-results {
		t.Fatal("out-of-order response went to another call")
	}
	_ = runner.Close()
	<-done
}
