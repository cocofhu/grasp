package sandboxtest

import (
	"errors"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/cocofhu/grasp/link"
)

func TestFixtureLaunchBinding(t *testing.T) {
	const native = "fixture-one"
	id := LocalID(native)
	target := link.Target{Service: link.SSH}
	for _, tc := range []struct {
		name, override, want, stale string
		online                      bool
	}{
		{"default", "", "launch-fixture-one", "launch-fixture-two", false},
		{"explicit", "fixture-generation", "fixture-generation", "launch-fixture-one", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fg := New(t)
			fg.RuntimeBinding = tc.override
			fg.Seed(id)
			fg.ServeSSH(t, id, &ssh.ServerConfig{})
			client := fg.Client()
			t.Cleanup(func() { _ = client.Close() })

			sb, err := client.Inspect(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			if sb.RuntimeBinding != tc.want || sb.RunnerOnline != tc.online {
				t.Fatal("wrong launch or Runner status in control response")
			}
			services := fixtureServices{owner: fg}
			conn, err := services.OpenStream(t.Context(), native, sb.RuntimeBinding, target)
			if err != nil {
				t.Fatal(err)
			}
			_ = conn.Close()
			if _, err := services.OpenStream(t.Context(), native, tc.stale, target); !errors.Is(err, link.ErrService) {
				t.Fatalf("obsolete launch accepted: %v", err)
			}
			fg.SetStatus(id, "stopped")
			stopped, err := client.Inspect(t.Context(), id)
			if err != nil || stopped.RunnerOnline {
				t.Fatalf("expected offline Runner after stop: %v", err)
			}
			if _, err := services.OpenStream(t.Context(), native, sb.RuntimeBinding, target); !errors.Is(err, link.ErrOffline) {
				t.Fatalf("stopped launch can still open SSH: %v", err)
			}
		})
	}
}
