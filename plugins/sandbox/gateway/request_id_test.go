package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/cocofhu/grasp/link"
)

func TestGatewayControlRequestID(t *testing.T) {
	ids := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ids <- r.Header.Get(link.RequestIDHeader)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	client := fixturePoolClient(server.URL, "")
	id := uuid.NewString()
	for _, tc := range []struct {
		ctx  context.Context
		want string
	}{{WithRequestID(t.Context(), id), id}, {t.Context(), ""}} {
		if err := client.requestControl(tc.ctx, http.MethodGet, inventoryPath, nil, nil); err != nil {
			t.Fatal(err)
		}
		if got := <-ids; got != tc.want {
			t.Fatalf("unexpected correlation ID: %q", got)
		}
	}
}

func TestFailedGatewayDial(t *testing.T) {
	var out bytes.Buffer
	ctx := zerolog.New(&out).With().Str("request_id", "test-dial").Logger().WithContext(t.Context())
	client := fixturePoolClient("http://localhost", "private-key")
	if _, err := client.openService(ctx, "private-id", "private-binding", link.Target{}); !errors.Is(err, link.ErrService) {
		t.Fatalf("unexpected invalid target error %v", err)
	}
	for _, want := range []string{"failed", "unknown"} {
		if want == "unknown" {
			recordDial(ctx, link.Turn, "private-operation", time.Now(), link.ErrOutcomeUnknown)
		}
		var entry map[string]any
		if json.Unmarshal(out.Bytes(), &entry) != nil || strings.Contains(out.String(), "private-") ||
			entry["event"] != "gateway.dial" || entry["request_id"] != "test-dial" || entry["outcome"] != want || entry["reason"] == nil ||
			entry["cost_ms"] == nil {
			t.Fatalf("unexpected gateway dial log %v", entry)
		}
		out.Reset()
	}
}
