package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	kube "sandbox-gateway/internal/driver/kubernetes"
	"sandbox-gateway/internal/models"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Use the real client-go metadata transport. An optional Secret inventory
// that never replies must leave enough budget to recheck and remove a guest.
func TestSecretInventoryCannotExhaustSweep(t *testing.T) {
	s, _ := sharedService(t)
	const apps = "/apis/apps/v1/namespaces/sandboxes/deployments"
	const ns = "/api/v1/namespaces/sandboxes"
	var deleted, blocked atomic.Bool
	dep := func(id string) appsv1.Deployment {
		return appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: "sandboxes", Name: "sbx-" + id, UID: "original", ResourceVersion: "9", Labels: map[string]string{"app.kubernetes.io/managed-by": "grasp-gateway", "sandbox-gateway.io/id": id}}}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case ns:
			fmt.Fprint(w, `{"kind":"Namespace","apiVersion":"v1","metadata":{"name":"sandboxes","uid":"first"}}`)
		case apps:
			_ = json.NewEncoder(w).Encode(appsv1.DeploymentList{Items: []appsv1.Deployment{dep("known"), dep("orphan")}})
		case ns + "/persistentvolumeclaims", ns + "/pods":
			fmt.Fprint(w, `{"items":[]}`)
		case ns + "/secrets":
			blocked.Store(true)
			<-r.Context().Done()
		case apps + "/sbx-orphan":
			if r.Method == http.MethodDelete {
				deleted.Store(true)
				fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Success"}`)
			} else if deleted.Load() {
				w.WriteHeader(http.StatusNotFound)
			} else {
				_ = json.NewEncoder(w).Encode(dep("orphan"))
			}
		case ns + "/persistentvolumeclaims/sbx-orphan-data", ns + "/secrets/sbx-orphan-env":
			w.WriteHeader(http.StatusNotFound)
		default:
			t.Error("unexpected operation", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "config")
	data := fmt.Sprintf(`apiVersion: v1
kind: Config
clusters:
- name: test
  cluster:
    server: %s
contexts:
- name: test
  context:
    cluster: test
current-context: test
`, server.URL)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := kube.New(kube.Options{Kubeconfig: path, Namespace: "sandboxes"})
	if err != nil {
		t.Fatal(err)
	}
	s.drv = d
	s.cfg.Pool.Target = d.Target()
	if err := s.cfg.Pool.ValidateStore(t.Context(), s.store); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Create(t.Context(), &models.Sandbox{ID: "known", Name: "known", Namespace: "sandboxes", Status: models.StatusRunning}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	n, err := s.SweepOrphans(ctx)
	if !blocked.Load() || !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil || !deleted.Load() || n != 1 {
		t.Fatal("optional inventory prevented cleanup", blocked.Load(), n, deleted.Load(), ctx.Err(), err)
	}
}
