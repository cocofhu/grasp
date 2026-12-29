package browser

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestProbeVNCReadyHappyPath(t *testing.T) {
	cdpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cdpLn.Close() })
	wsLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = wsLn.Close() })

	cdpSrv := &http.Server{Handler: hiddenTargetProbeMux(t)}
	go func() { _ = cdpSrv.Serve(cdpLn) }()
	t.Cleanup(func() { _ = cdpSrv.Close() })

	// Accept one TCP connection for websockify readiness (probe just dials).
	go func() {
		conn, err := wsLn.Accept()
		if err == nil {
			_ = conn.Close()
		}
	}()

	s, _ := newResolverService(map[string]string{"browser": cdpLn.Addr().String(), "binding": "launch-a", "stream": wsLn.Addr().String()})
	s.readyProbe = s.probeVNCReady // use real probeVNCReady
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	defer s.Stop()
	if _, err := s.OpenInSandbox(ctx, testViewer("sb"), allowViewer, "about:blank"); err != nil {
		t.Fatalf("probe at registered endpoints: %v", err)
	}
	if !s.browserDial(desktopLaunch{name: "sb", binding: "launch-a"}).probeTabCreate(ctx) {
		t.Fatal("expected tab create ok")
	}
}
