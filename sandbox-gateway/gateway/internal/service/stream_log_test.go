package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"github.com/cocofhu/grasp/link"
)

func TestLoggedStreamHandshake(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{link.ErrOutcomeUnknown, "unknown"}, {link.ErrOffline, "rejected"}, {nil, "upgraded"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			var buf bytes.Buffer
			done := make(chan bool, 1)
			lg := zerolog.New(&buf).With().Str("request_id", "request-a").Logger()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				obs := newStreamLog(lg.WithContext(r.Context()), "entry")
				done <- obs.serve(t.Context(), w, r, "private-binding", func(target link.OpenRequest) (net.Conn, error) {
					if tc.err != nil {
						return nil, tc.err
					}
					a, b := net.Pipe()
					_ = b.Close()
					return a, nil
				})
			}))
			defer srv.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			conn, err := link.DialService(ctx, srv.Client().Transport.(*http.Transport), srv.URL, "private-token", "private-binding", link.Target{Service: link.Activity})
			if conn != nil {
				_ = conn.Close()
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("unexpected result %v", err)
			}
			select {
			case up := <-done:
				if up != (tc.err == nil) {
					t.Fatal("wrong upgrade state")
				}
			case <-ctx.Done():
				t.Fatal("stream did not close")
			}
			if strings.Contains(buf.String(), "private-") {
				t.Fatal("stream leaked credentials")
			}
			var ev map[string]any
			decoder := json.NewDecoder(&buf)
			if err := decoder.Decode(&ev); err != nil || ev["event"] != "gateway.stream.open" || ev["outcome"] != tc.want || ev["request_id"] != "request-a" || ev["operation_id"] == nil || ev["open_ms"] == nil || ev["reason"] == nil || ev["hop"] != "entry" {
				t.Fatalf("wrong open event %v (%v)", ev, err)
			}
			if tc.err == nil {
				var closeEv map[string]any
				if err := decoder.Decode(&closeEv); err != nil || closeEv["event"] != "gateway.stream.close" || closeEv["operation_id"] != ev["operation_id"] {
					t.Fatalf("wrong close event %v", closeEv)
				}
			}
		})
	}
}

func TestProviderCallLog(t *testing.T) {
	for _, tc := range []struct {
		op, outcome, reason string
		err                 error
	}{
		{"start", "completed", "ok", nil},
		{"create", "failed", "provider_error", errors.New("private-provider-response")},
	} {
		var out bytes.Buffer
		ctx := zerolog.New(&out).With().Str("request_id", "provider-test").Logger().WithContext(t.Context())
		recordProvider(ctx, tc.op, time.Now(), tc.err)
		var entry map[string]any
		if json.Unmarshal(out.Bytes(), &entry) != nil || strings.Contains(out.String(), "private-") ||
			entry["event"] != "provider.call" || entry["operation"] != tc.op || entry["outcome"] != tc.outcome ||
			entry["reason"] != tc.reason || entry["cost_ms"] == nil || entry["request_id"] != "provider-test" {
			t.Fatalf("unexpected provider log %v", entry)
		}
	}
}
