package daemon

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
)

func TestTurnBindsOuterOperationBeforeProxy(t *testing.T) {
	op := link.TurnOperation("one")
	r := runtime{api: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })}
	for _, tc := range []struct {
		path, op string
		want     int
	}{
		{link.TurnStartPath, op, 204},
		{link.TurnObservePath, op, 204},
		{link.TurnStartPath, link.TurnOperation("other"), 400},
		{link.TurnObservePath, "", 400},
		{"/ws", op, 400},
	} {
		caller, runner := net.Pipe()
		_ = caller.SetDeadline(time.Now().Add(3 * time.Second))
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer func() { _ = runner.Close() }()
			r.turn(t.Context(), op, runner)
		}()
		req, err := http.NewRequest(http.MethodGet, "http://test"+tc.path+"?epoch=1&operation="+tc.op, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = req.Write(caller); err != nil {
			t.Fatal(err)
		}
		res, err := http.ReadResponse(bufio.NewReader(caller), req)
		if err != nil || res.StatusCode != tc.want {
			t.Fatal("invalid dispatch", res, err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		_ = caller.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("leaked stream")
		}
	}
}
