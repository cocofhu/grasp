package kubernetes

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"sandbox-gateway/internal/driver"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/rest/fake"
)

// Only replace the wire. Real typed and metadata clients must debit one
// budget. Virtual time measures local throttling independently of API latency.
func TestRunnerClientBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		seed, spec, live := createRunnerResources(t)
		ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "guests", UID: "first"}}
		const root = "/api/v1/namespaces/guests"
		resources := map[string]any{
			root:                                  ns,
			root + "/pods":                        &corev1.PodList{Items: []corev1.Pod{*live.pod}},
			root + "/secrets/" + live.secret.Name: live.secret,
			root + "/persistentvolumeclaims/" + live.pvc.Name:              live.pvc,
			"/apis/apps/v1/namespaces/guests/deployments/" + live.dep.Name: live.dep,
			root + "/secrets": &metav1.PartialObjectMetadataList{TypeMeta: metav1.TypeMeta{
				APIVersion: "meta.k8s.io/v1", Kind: "PartialObjectMetadataList"}},
		}
		calls := 0
		api := fake.CreateHTTPClient(func(r *http.Request) (*http.Response, error) {
			value, ok := resources[r.URL.Path]
			if !ok || r.Method != http.MethodGet {
				t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
			}
			calls++
			data, err := json.Marshal(value)
			if err != nil {
				return nil, err
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(bytes.NewReader(data))}, nil
		})
		d, err := newForConfig(seed.opts, &rest.Config{Host: "https://cluster.invalid", Transport: api.Transport})
		if err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		start := time.Now()
		if _, err := d.NamespaceUID(ctx); err != nil {
			t.Fatal(err)
		}
		// Pin the namespace once, then interleave status (2 reads), stream
		// admission (5) and command authorization (5) with inventory.
		for range 4 {
			if status, err := d.Status(ctx, spec.ID); err != nil || status != driver.StatusRunning {
				t.Fatalf("status %v: %v", status, err)
			}
			if !d.VerifyRunner(ctx, spec) || !d.VerifyRunnerCommand(ctx, spec) {
				t.Fatal("live Runner denied")
			}
		}
		if _, err := d.listSecretMetadata(ctx, metav1.ListOptions{}); err != nil {
			t.Fatal(err)
		}
		if elapsed := time.Since(start); calls != 50 || elapsed != 0 {
			t.Fatalf("startup burst took %v for %d reads", elapsed, calls)
		}
		// Inventory spent the last token. A fresh namespace check must wait
		// for the next one and still reject a replaced namespace.
		ns.UID = "replaced"
		if _, err := d.NamespaceUID(ctx); err == nil || calls != 51 || time.Since(start) != 40*time.Millisecond {
			t.Fatalf("namespace recheck after %v, reads=%d, err=%v", time.Since(start), calls, err)
		}
		// A different cluster must not inherit this driver's exhausted bucket.
		other, err := newForConfig(seed.opts, &rest.Config{Host: "https://other.invalid", Transport: api.Transport})
		if err != nil {
			t.Fatal(err)
		}
		if uid, err := other.NamespaceUID(ctx); err != nil || uid != "replaced" || time.Since(start) != 40*time.Millisecond {
			t.Fatalf("independent driver took %v from start, UID=%q, err=%v", time.Since(start), uid, err)
		}
	})
}
