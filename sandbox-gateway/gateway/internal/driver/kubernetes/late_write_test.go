package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sandbox-gateway/internal/driver"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ktesting "k8s.io/client-go/testing"
)

func TestSecretMetadataInventory(t *testing.T) {
	for _, code := range []int{http.StatusOK, http.StatusForbidden, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Query().Get("labelSelector") != "app.kubernetes.io/managed-by=grasp-gateway-first" {
					t.Error("unscoped inventory", r.Method, r.URL)
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/apis/apps/v1/namespaces/guests/deployments":
					fmt.Fprint(w, `{"kind":"DeploymentList","apiVersion":"apps/v1","items":[]}`)
				case "/api/v1/namespaces/guests/persistentvolumeclaims":
					fmt.Fprint(w, `{"kind":"PersistentVolumeClaimList","apiVersion":"v1","items":[{"metadata":{"name":"sbx-disk-data","namespace":"guests","labels":{"sandbox-gateway.io/id":"disk"}}}]}`)
				case "/api/v1/namespaces/guests/secrets":
					if !strings.Contains(r.Header.Get("Accept"), "PartialObjectMetadataList") {
						t.Error("requested Secret payloads")
					}
					w.WriteHeader(code)
					if code != http.StatusOK {
						fmt.Fprintf(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","code":%d}`, code)
						return
					}
					fmt.Fprint(w, `{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadataList","items":[{"metadata":{"name":"sbx-alone-env","namespace":"guests","labels":{"app.kubernetes.io/managed-by":"grasp-gateway-first","sandbox-gateway.io/id":"alone"}}}]}`)
				default:
					t.Error("unexpected request", r.URL)
				}
			}))
			defer api.Close()
			path := filepath.Join(t.TempDir(), "kubeconfig")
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
`, api.URL)
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			d, err := New(Options{Kubeconfig: path, Namespace: "guests", InstallationID: "first"})
			if err != nil {
				t.Fatal(err)
			}
			rows, err := d.List(t.Context())
			switch code {
			case http.StatusOK:
				if err != nil || len(rows) != 2 {
					t.Fatal("missed orphan", len(rows), err)
				}
			case http.StatusForbidden:
				if err != nil || len(rows) != 1 || rows[0].ID != "disk" {
					t.Fatal("minimal role lost PVC inventory", err)
				}
			default:
				if err == nil {
					t.Fatal("ignored inventory outage")
				}
			}
		})
	}
}

func TestColdRepairPinsDeployment(t *testing.T) {
	ctx := t.Context()
	d, cs, spec := boundGateway(t)
	if repair, err := d.PrepareColdRepair(ctx, spec); err != nil || repair != nil {
		t.Fatal("cannot retry absent attempt", err)
	}
	if _, err := d.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	deps := cs.AppsV1().Deployments("guests")
	dep, err := deps.Get(ctx, d.resourceName(spec.ID), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	dep.UID, dep.ResourceVersion = "attempt-uid", "123"
	update := func() {
		t.Helper()
		if _, err := deps.Update(ctx, dep, metav1.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	update()
	repair, err := d.PrepareColdRepair(ctx, spec)
	if err != nil || repair == nil {
		t.Fatal("failed to prepare conditional repair", err)
	}
	dep.Status.ReadyReplicas = 1
	dep.ResourceVersion = "124"
	update()
	cs.PrependReactor("delete", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
		if dep.Status.ReadyReplicas == 0 {
			return false, nil, nil
		}
		opts := a.(ktesting.DeleteAction).GetDeleteOptions()
		pre := opts.Preconditions
		if pre == nil || pre.UID == nil || *pre.UID != "attempt-uid" || pre.ResourceVersion == nil || *pre.ResourceVersion != "123" {
			t.Fatal("unconditional deletion")
		}
		return true, nil, apierrors.NewConflict(corev1.Resource("deployments"), dep.Name, errors.New("ready"))
	})
	if err := repair.Remove(ctx); !apierrors.IsConflict(err) {
		t.Fatal("ignored concurrent readiness", err)
	}
	if h, err := d.ObserveCreate(ctx, spec); err != nil || h == nil || h.Status != driver.StatusRunning {
		t.Fatal("failed to adopt original", err)
	}
	if repair, err := d.PrepareColdRepair(ctx, spec); err == nil || repair != nil {
		t.Fatal("authorized removal after readiness")
	}
	dep.Status.ReadyReplicas = 0
	update()
	repair, err = d.PrepareColdRepair(ctx, spec)
	if err != nil || repair == nil {
		t.Fatal(err)
	}
	if err := repair.Remove(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.CoreV1().PersistentVolumeClaims("guests").Get(ctx, d.pvcName(spec.ID), metav1.GetOptions{}); err != nil {
		t.Fatal("removed recovery volume", err)
	}
}

func TestColdRepairRejectsUnknownResources(t *testing.T) {
	for _, resource := range []string{"deployments", "secrets", "persistentvolumeclaims", "changed-volume", "namespace"} {
		t.Run(resource, func(t *testing.T) {
			ctx := t.Context()
			d, cs, spec := boundGateway(t)
			cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
				obj := a.(ktesting.CreateAction).GetObject().(metav1.Object)
				obj.SetUID("unready")
				obj.SetResourceVersion("7")
				return false, nil, nil
			})
			if _, err := d.Create(ctx, spec); err != nil {
				t.Fatal(err)
			}
			if resource == "namespace" {
				repair, err := d.PrepareColdRepair(ctx, spec)
				if err != nil || repair == nil {
					t.Fatal(err)
				}
				cs.PrependReactor("get", "namespaces", func(ktesting.Action) (bool, runtime.Object, error) {
					return true, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{UID: "other"}}, nil
				})
				if err := repair.Remove(ctx); err == nil {
					t.Fatal("accepted namespace replacement")
				}
				return
			}
			if resource == "changed-volume" {
				cs.PrependReactor("get", volumeResource, func(ktesting.Action) (bool, runtime.Object, error) {
					return true, &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Namespace: "guests"}}, nil
				})
			} else {
				cs.PrependReactor("get", resource, func(ktesting.Action) (bool, runtime.Object, error) { return true, nil, errors.New("lookup failed") })
			}
			if repair, err := d.PrepareColdRepair(ctx, spec); err == nil || repair != nil {
				t.Fatal("authorized deletion without proof")
			}
		})
	}
}

func TestPrerequisiteOperationAndWriteErrors(t *testing.T) {
	ctx := t.Context()
	d, cs, spec := boundGateway(t)
	if _, err := d.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	for _, resource := range []string{secretResource, volumeResource} {
		pending := spec
		pending.PendingResource = resource
		if found, err := d.CreateCommitted(ctx, pending); err != nil || !found {
			t.Fatal("missed committed prerequisite", resource, err)
		}
		pending.CreateID = "older"
		if found, err := d.CreateCommitted(ctx, pending); err == nil || found {
			t.Fatal("accepted different generation", resource)
		}
		for _, cause := range []error{context.DeadlineExceeded, context.Canceled, apierrors.NewTimeoutError("timed out", 1), apierrors.NewServiceUnavailable("lost response")} {
			err := writeResult(spec, resource, cause)
			var w *driver.PendingWrite
			if !errors.Is(err, cause) || !errors.Is(err, driver.ErrCreateUncertain) || !errors.As(err, &w) || w.Resource != resource || w.Error() == "" {
				t.Error("discarded write identity", err)
			}
		}
		for _, cause := range []error{apierrors.NewBadRequest("invalid"), errors.New("rejected")} {
			if err := writeResult(spec, resource, cause); err != cause {
				t.Error("misclassified rejection", err)
			}
		}
	}
	spec.PendingResource = "unknown"
	if found, err := d.CreateCommitted(ctx, spec); found || err == nil {
		t.Fatal("accepted unknown resource")
	}
	spec.PendingResource = ""
	cs.PrependReactor("update", secretResource, func(ktesting.Action) (bool, runtime.Object, error) { return true, nil, context.DeadlineExceeded })
	if err := d.ensureSecret(ctx, spec, nil); !errors.Is(err, driver.ErrCreateUncertain) {
		t.Fatal("lost update ambiguity", err)
	}
}

func TestCancelUsesVerifiedVersion(t *testing.T) {
	d, cs, spec := boundGateway(t)
	ctx := t.Context()
	spec.CreateID, spec.ReinstallID = "", "replacement"
	if _, err := d.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	deps := cs.AppsV1().Deployments("guests")
	dep, err := deps.Get(ctx, d.resourceName(spec.ID), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	dep.UID, dep.ResourceVersion = "replacement", "10"
	if _, err := deps.Update(ctx, dep, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	wrong := spec
	wrong.ReinstallID = "other"
	if committed, err := d.DestroyPending(ctx, wrong); committed || err == nil {
		t.Fatal("deleted unrelated replacement")
	}
	reads := 0
	cs.PrependReactor("get", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
		reads++
		if reads > 1 {
			t.Fatal("looked up a different version before deletion")
		}
		return false, nil, nil
	})
	cs.PrependReactor("delete", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
		pre := a.(ktesting.DeleteAction).GetDeleteOptions().Preconditions
		if pre == nil || pre.UID == nil || *pre.UID != "replacement" || pre.ResourceVersion == nil || *pre.ResourceVersion != "10" {
			t.Fatal("lost version at delete")
		}
		return true, nil, apierrors.NewConflict(corev1.Resource("deployments"), dep.Name, errors.New("changed"))
	})
	if _, err := d.DestroyPending(ctx, spec); !apierrors.IsConflict(err) {
		t.Fatal("retired a changed deployment", err)
	}
}

func TestCancelUnconfirmedSecretUpdate(t *testing.T) {
	d, cs, spec := boundGateway(t)
	ctx := t.Context()
	if err := d.ensureSecret(ctx, spec, nil); err != nil {
		t.Fatal(err)
	}
	secrets := cs.CoreV1().Secrets("guests")
	secret, err := secrets.Get(ctx, d.secretName(spec.ID), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	secret.UID, secret.ResourceVersion = "original", "10"
	if _, err := secrets.Update(ctx, secret, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	cs.PrependReactor("update", secretResource, func(a ktesting.Action) (bool, runtime.Object, error) {
		obj := a.(ktesting.UpdateAction).GetObject().(*corev1.Secret)
		if obj.UID != secret.UID || obj.ResourceVersion != secret.ResourceVersion {
			t.Fatal("unconditional update")
		}
		return true, nil, context.DeadlineExceeded
	})
	spec.CreateID, spec.ReinstallID = "", "replacement"
	var pending *driver.PendingWrite
	if err := d.ensureSecret(ctx, spec, nil); !errors.As(err, &pending) || pending.UID != "original" {
		t.Fatal("missing versioned update", err)
	}
	spec.PendingResource, spec.PendingUID = pending.Resource, "new-object"
	if _, err := d.DestroyPending(ctx, spec); err == nil {
		t.Fatal("deleted a different Secret")
	}
	spec.PendingUID = pending.UID
	if committed, err := d.DestroyPending(ctx, spec); !committed || err != nil {
		t.Fatal("could not remove previous version", err)
	}
	if _, err := secrets.Get(ctx, secret.Name, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatal("Secret remains", err)
	}
}

func TestColdRepairRejectsUnrecordedGeneration(t *testing.T) {
	for _, mode := range []string{"unknown", "wrong-step", "uid", "missing-uid", "missing-version", "template", "volume", "claim", "secret-operation", "secret-binding", "reinstall"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			d, cs, spec := boundGateway(t)
			if _, err := d.Create(ctx, spec); err != nil {
				t.Fatal(err)
			}
			objects, err := d.replacementObjects(ctx, spec.ID)
			if err != nil {
				t.Fatal(err)
			}
			dep := objects[""].(*appsv1.Deployment)
			dep.UID, dep.ResourceVersion = "early", "41"
			dep.Status.ReadyReplicas = 1
			dep.Spec.Template.Annotations[createAnnotation] = "earlier"
			pvc := objects[volumeResource]
			pvc.SetUID("volume")
			pvc.SetResourceVersion("21")
			secret := objects[secretResource].(*corev1.Secret)
			secret.UID, secret.ResourceVersion = "secret", "35"
			spec.Previous = &driver.ReplacementInventory{
				Earlier:   []driver.InFlightWrite{{ResourceIdentity: driver.ResourceIdentity{CreateID: "earlier"}}},
				Resources: map[string]driver.ResourceIdentity{volumeResource: identity(pvc)},
			}
			switch mode {
			case "unknown":
				dep.Spec.Template.Annotations[createAnnotation] = "unknown"
			case "wrong-step":
				spec.Previous.Earlier[0].Resource = secretResource
			case "uid":
				spec.Previous.Earlier = nil
				spec.Previous.Resources[""] = identity(dep)
				dep.UID = "reused"
			case "missing-uid":
				dep.UID = ""
			case "missing-version":
				dep.ResourceVersion = ""
			case "template":
				dep.Spec.Template.Labels = nil
			case "volume":
				pvc.SetUID("reused")
			case "claim":
				dep.Spec.Template.Spec.Volumes[0].PersistentVolumeClaim.ClaimName = "other"
			case "secret-operation":
				secret.Annotations[createAnnotation] = "another"
			case "secret-binding":
				secret.StringData["GRASP_RUNTIME_KEY"] = "unknown"
			case "reinstall":
				dep.Spec.Template.Annotations[reinstallAnnotation] = "another"
			}
			for resource, obj := range objects {
				if resource == "" {
					resource = "deployments"
				}
				cs.PrependReactor("get", resource, func(ktesting.Action) (bool, runtime.Object, error) {
					return true, obj.(runtime.Object), nil
				})
			}
			cs.ClearActions()
			if repair, err := d.PrepareColdRepair(ctx, spec); err == nil || errors.Is(err, driver.ErrColdReady) || repair != nil {
				t.Fatal("accepted an unrelated or unverifiable generation", err)
			}
			for _, a := range cs.Actions() {
				if a.GetVerb() != "get" {
					t.Fatal("changed an unverified resource")
				}
			}
		})
	}
}
