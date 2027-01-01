//go:build gatewaycontract

package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/service"

	"github.com/cocofhu/grasp/link"
	"github.com/google/uuid"
)

// The two Go modules keep independent dependency graphs. Run the Server
// package's test binary as a client of the actual Gateway control router.
func TestManagerLaunchContract(t *testing.T) {
	client := os.Getenv("TEST_MANAGER_BINARY")
	if client == "" || os.Getenv("TEST_POSTGRES_DSN") == "" {
		t.Fatal("the launch contract requires the Manager test binary and PostgreSQL")
	}
	for _, tc := range []struct {
		name                    string
		readyAt, polls, deletes int32
	}{
		{"ready-before-first-poll", 1, 1, 0},
		{"ready-before-second-poll", 2, 2, 0},
		{"timeout-before-commit", 0, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, svc, commit := lateCreateRouter(t)
			cfg := config.Default()
			cfg.Auth.APIKeys = []string{"contract-pool"}
			router := NewControlRouter(NewHandler(svc), cfg)
			requestID := uuid.NewString()
			var gets, deletes, posts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get(link.RequestIDHeader) != requestID {
					t.Errorf("request ID missing on %s", r.Method)
				}
				switch r.Method {
				case http.MethodPost:
					posts.Add(1)
				case http.MethodGet:
					if err := svc.Drain(r.Context()); err != nil {
						t.Error(err)
					}
					if gets.Add(1) == tc.readyAt {
						if err := commit(); err != nil {
							t.Error(err)
						}
					}
				case http.MethodDelete:
					deletes.Add(1)
				}
				router.ServeHTTP(w, r)
				if w.Header().Get(link.RequestIDHeader) != requestID {
					t.Errorf("request ID not accepted on %s", r.Method)
				}
			}))
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, client, "-test.run=^TestLaunchAgainstGateway$")
			cmd.Env = []string{"TEST_REQUEST_ID=" + requestID, "TEST_GATEWAY_URL=" + server.URL, "TEST_GATEWAY_CANCEL=" + strconv.FormatBool(tc.deletes > 0)}
			out, err := cmd.CombinedOutput()
			server.Close()
			if err != nil {
				t.Fatalf("Manager launch: %v\n%s", err, out)
			}
			if posts.Load() != 1 || gets.Load() != tc.polls || deletes.Load() != tc.deletes {
				t.Fatalf("POST=%d GET=%d DELETE=%d", posts.Load(), gets.Load(), deletes.Load())
			}
			if tc.deletes == 0 {
				return
			}
			rows, err := svc.List(service.ListFilter{})
			if err != nil || len(rows) != 1 || rows[0].Status != models.StatusDeleting {
				t.Fatal("lost cleanup intent", err)
			}
			if err := commit(); err != nil {
				t.Fatal(err)
			}
			svc.ReconcileOnStartup(ctx)
			if rows, err = svc.List(service.ListFilter{}); err != nil || len(rows) != 0 {
				t.Fatal("pending deletion did not finish", err)
			}
			if removed, err := svc.SweepOrphans(ctx); err != nil || removed != 0 {
				t.Fatal("cancellation leaked Kubernetes resources", removed, err)
			}
		})
	}
}
