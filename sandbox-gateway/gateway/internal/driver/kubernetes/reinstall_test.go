package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"sandbox-gateway/internal/driver"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

func reinstallGateway(t *testing.T) (*Driver, *fake.Clientset, driver.Spec) {
	t.Helper()
	d, cs, spec := boundGateway(t)
	cs.PrependReactor("create", secretResource, func(a ktesting.Action) (bool, runtime.Object, error) {
		sec := a.(ktesting.CreateAction).GetObject().(*corev1.Secret)
		sec.UID, sec.ResourceVersion = "original", "8"
		return false, nil, nil
	})
	if _, err := d.Create(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	cs.ClearActions()
	return d, cs, spec
}

func TestReinstallCheckpointsFenceCleanup(t *testing.T) {
	steps := []string{removingOriginal, secretResource, volumeResource, ""}
	for _, limit := range []int{0, 1, 2, 3, 4} {
		t.Run([]string{"before-delete", "before-secret", "before-volume", "before-deployment", "completed"}[limit], func(t *testing.T) {
			ctx := t.Context()
			d, cs, spec := reinstallGateway(t)
			spec.CreateID, spec.ReinstallID = "", "new"
			var saved driver.Spec
			var checkpoints []string
			rejected := errors.New("checkpoint unavailable")
			err := d.ReinstallTracked(ctx, spec, false, func(next driver.Spec) error {
				if next.Previous == nil || len(next.Previous.Resources) != 3 || next.Previous.Resources[""].CreateID != "initial" {
					t.Fatal("missing original inventory")
				}
				if len(checkpoints) == limit {
					return rejected
				}
				saved = next
				checkpoints = append(checkpoints, next.PendingResource)
				return nil
			})
			if !slices.Equal(checkpoints, steps[:limit]) || (limit == len(steps) && err != nil) || (limit < len(steps) && !errors.Is(err, rejected)) {
				t.Fatal("wrong checkpoints", checkpoints, err)
			}
			if limit == 0 {
				for _, a := range cs.Actions() {
					if a.GetVerb() == "delete" {
						t.Fatal("removed resources before checkpoint")
					}
				}
				return
			}
			// The last durable step may have committed even when the next
			// checkpoint fails. A new owner has only the saved specification.
			peer := NewFromClient(cs, d.opts)
			if _, err := peer.NamespaceUID(ctx); err != nil {
				t.Fatal(err)
			}
			if confirmed, err := peer.DestroyPending(ctx, saved); err != nil || !confirmed {
				t.Fatal("failed to retire committed step", confirmed, err)
			}
			if rows, err := peer.List(ctx); err != nil || len(rows) != 0 {
				t.Fatal("leaked replacement resources", err)
			}
		})
	}
}

func TestReinstallInventoryRefusesAmbiguousObjects(t *testing.T) {
	for _, mode := range []string{"lookup", "owner", "template", "unrelated", "missing-namespace", "update-uid", "precondition"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			d, cs, spec := reinstallGateway(t)
			spec.CreateID, spec.ReinstallID = "", "replacement"
			var saved driver.Spec
			cs.ClearActions()
			switch mode {
			case "owner", "template":
				cs.PrependReactor("get", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
					obj, err := cs.Tracker().Get(a.GetResource(), a.GetNamespace(), a.(ktesting.GetAction).GetName())
					if err != nil {
						return true, nil, err
					}
					dep := obj.(*appsv1.Deployment)
					if mode == "owner" {
						dep.Labels = nil
					} else {
						dep.Spec.Template.Labels = nil
					}
					return true, dep, nil
				})
			case "lookup":
				cs.PrependReactor("get", secretResource, func(ktesting.Action) (bool, runtime.Object, error) {
					return true, nil, apierrors.NewServiceUnavailable("lookup")
				})
			case "missing-namespace":
				if err := cs.CoreV1().Namespaces().Delete(ctx, "guests", metav1.DeleteOptions{}); err != nil {
					t.Fatal(err)
				}
				cs.ClearActions()
			case "precondition":
				cs.PrependReactor("delete", volumeResource, func(ktesting.Action) (bool, runtime.Object, error) {
					return true, nil, errors.New("volume version changed")
				})
			}
			err := d.ReinstallTracked(ctx, spec, false, func(next driver.Spec) error { saved = next; return nil })
			switch mode {
			case "unrelated", "update-uid":
				if err != nil {
					t.Fatal(err)
				}
				cs.ClearActions()
				if mode == "unrelated" {
					saved.ReinstallID = "different"
				} else {
					saved.PendingResource, saved.PendingUID = secretResource, "another"
				}
				if _, err := d.DestroyPending(ctx, saved); err == nil {
					t.Fatal("accepted unknown generation or UID")
				}
			case "precondition":
				if err == nil || saved.PendingResource != removingOriginal {
					t.Fatal("advanced after failed delete", err)
				}
				return
			default:
				if err == nil || saved.Previous != nil {
					t.Fatal("committed without inventory")
				}
			}
			for _, a := range cs.Actions() {
				if a.GetVerb() != "get" {
					t.Fatal("mutated ambiguous object", a.GetVerb())
				}
			}
		})
	}
}

func TestReinstallSecretPreconditions(t *testing.T) {
	for _, mode := range []string{"keep-volume", "missing-uid", "missing-version"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			d, cs, spec := reinstallGateway(t)
			secrets := cs.CoreV1().Secrets("guests")
			sec, err := secrets.Get(ctx, d.secretName(spec.ID), metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "missing-uid":
				sec.UID = ""
			case "missing-version":
				sec.ResourceVersion = ""
			}
			if _, err := secrets.Update(ctx, sec, metav1.UpdateOptions{}); err != nil {
				t.Fatal(err)
			}
			cs.ClearActions()
			spec.CreateID, spec.ReinstallID = "", "replacement"
			var steps []string
			err = d.ReinstallTracked(ctx, spec, true, func(next driver.Spec) error {
				steps = append(steps, next.PendingResource, next.PendingUID)
				return nil
			})
			if mode == "keep-volume" {
				if err != nil || !slices.Equal(steps, []string{removingOriginal, "", secretResource, "original", "", ""}) {
					t.Fatal("unexpected checkpoints for retained PVC", steps, err)
				}
				return
			}
			if err == nil || !slices.Equal(steps, []string{removingOriginal, ""}) {
				t.Fatal("recorded a write without a conditional target", steps, err)
			}
			for _, a := range cs.Actions() {
				if a.GetVerb() == "update" || a.GetVerb() == "create" {
					t.Fatal("unconditional replacement", a.GetResource())
				}
			}
		})
	}
}

func TestRejectionDetailsExcludeSubmittedValues(t *testing.T) {
	const submitted = "test-only-submitted-value"
	quota := apierrors.NewForbidden(corev1.Resource(submitted), submitted, errors.New("exceeded quota: "+submitted))
	limit := apierrors.NewForbidden(corev1.Resource("deployments"), submitted, errors.New("quota exceeded"))
	policy := apierrors.NewForbidden(corev1.Resource("deployments"), submitted, errors.New("policy denied: quota exceeded by "+submitted))
	invalid := apierrors.NewInvalid(corev1.SchemeGroupVersion.WithKind(submitted).GroupKind(), submitted,
		field.ErrorList{field.Invalid(field.NewPath(submitted), submitted, "quota exceeded")})
	unknown := apierrors.NewConflict(corev1.Resource(submitted), submitted, errors.New(submitted))
	unknown.ErrStatus.Reason = submitted
	for _, tc := range []struct {
		name, verb, resource string
		cause                error
		want                 string
	}{
		{"quota", "update", secretResource, quota, "Secret (HTTP 403 Forbidden, quota exceeded)"},
		{"deployment-quota", "create", "deployments", limit, "Deployment (HTTP 403 Forbidden, quota exceeded)"},
		{"invalid", "create", volumeResource, invalid, "PersistentVolumeClaim (HTTP 422 Invalid)"},
		{"unknown-reason", "create", "deployments", unknown, "Deployment (HTTP 409)"},
		{"policy", "create", "deployments", policy, "Deployment (HTTP 403 Forbidden)"},
		{"invalid-code", "update", secretResource, &apierrors.StatusError{ErrStatus: metav1.Status{Code: -123456, Message: submitted}}, "Secret"},
		{"no-status", "update", secretResource, errors.New(submitted), "Secret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, cs, spec := reinstallGateway(t)
			spec.CreateID, spec.ReinstallID = "", "replacement"
			spec.Env["EXAMPLE"] = submitted
			cs.PrependReactor(tc.verb, tc.resource, func(ktesting.Action) (bool, runtime.Object, error) {
				return true, nil, fmt.Errorf("%s: %w", submitted, tc.cause)
			})
			err := d.ReinstallTracked(t.Context(), spec, false, func(driver.Spec) error { return nil })
			if !errors.Is(err, driver.ErrReplacementRejected) || !errors.Is(err, tc.cause) || errors.Is(err, driver.ErrCreateUncertain) {
				t.Fatal("lost the original rejection or its classification")
			}
			if got := err.Error(); got != "replacement write rejected for "+tc.want {
				t.Errorf("unexpected public rejection %q", got)
			}
		})
	}
}

func TestReinstallSecretTimeoutSeparatesCreateAndUpdate(t *testing.T) {
	for _, verb := range []string{"create", "update"} {
		t.Run(verb, func(t *testing.T) {
			checkInterruptedSecret(t, verb, context.DeadlineExceeded, false)
		})
		t.Run(verb+"-canceled", func(t *testing.T) {
			checkInterruptedSecret(t, verb, context.Canceled, false)
		})
		t.Run(verb+"-lost-reply", func(t *testing.T) {
			checkInterruptedSecret(t, verb, context.DeadlineExceeded, true)
		})
	}
}

func checkInterruptedSecret(t *testing.T, verb string, cause error, committed bool) {
	t.Helper()
	ctx := t.Context()
	d, cs, spec := reinstallGateway(t)
	uid, version := "original", "8"
	if verb == "create" {
		uid, version = "", ""
		if err := cs.CoreV1().Secrets("guests").Delete(ctx, d.secretName(spec.ID), metav1.DeleteOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	spec.CreateID, spec.ReinstallID = "", "replacement"
	var saved driver.Spec
	writes := 0
	cs.PrependReactor(verb, secretResource, func(a ktesting.Action) (bool, runtime.Object, error) {
		writes++
		sec := a.(interface{ GetObject() runtime.Object }).GetObject().(*corev1.Secret)
		if saved.PendingResource != secretResource || saved.PendingUID != uid || saved.ReinstallID != spec.ReinstallID ||
			!matchesOperation(sec.Annotations, saved) || string(sec.UID) != uid || sec.ResourceVersion != version {
			t.Fatalf("wrong %s checkpoint or preconditions: resource=%q uid=%q", verb, saved.PendingResource, saved.PendingUID)
		}
		if committed {
			commitReinstallSecret(t, cs, a, sec)
		}
		return true, nil, cause
	})
	err := d.ReinstallTracked(ctx, spec, true, func(next driver.Spec) error { saved = next; return nil })
	var pending *driver.PendingWrite
	if writes != 1 || !errors.As(err, &pending) || !errors.Is(err, cause) || pending.Resource != secretResource || pending.UID != uid {
		t.Fatal("lost pending Secret", writes, err)
	}
	for _, a := range cs.Actions() {
		if a.GetVerb() == "create" || a.GetVerb() == "update" {
			if !a.Matches(verb, secretResource) {
				t.Fatal("unexpected write", a.GetVerb(), a.GetResource())
			}
		}
	}
	if found, err := d.CreateCommitted(ctx, saved); err != nil || found != committed {
		t.Fatal("wrong write confirmation", found, err)
	}
	if settled, err := d.DestroyPending(ctx, saved); err != nil || settled != (committed || verb == "update") {
		t.Fatal("wrong cancellation result", settled, err)
	}
	if rows, err := d.List(ctx); err != nil || len(rows) != 0 {
		t.Fatal("remaining original resources", err)
	}
}

func commitReinstallSecret(t *testing.T, cs *fake.Clientset, a ktesting.Action, sec *corev1.Secret) {
	t.Helper()
	obj := sec.DeepCopy()
	obj.ResourceVersion = "9"
	if a.GetVerb() == "create" {
		obj.UID = "replacement"
		if err := cs.Tracker().Create(a.GetResource(), obj, a.GetNamespace()); err != nil {
			t.Fatal(err)
		}
	} else if err := cs.Tracker().Update(a.GetResource(), obj, a.GetNamespace()); err != nil {
		t.Fatal(err)
	}
}

func TestLateWriteRecheckedAtReplacementCheckpoint(t *testing.T) {
	for _, mode := range []string{"adopt", "wrong-id", "unknown", "lookup-error", "lost-checkpoint", "not-yet-visible"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			d, cs, spec := reinstallGateway(t)
			deps := cs.AppsV1().Deployments("guests")
			late, err := deps.Get(ctx, d.resourceName(spec.ID), metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if mode != "unknown" {
				if err := deps.Delete(ctx, late.Name, metav1.DeleteOptions{}); err != nil {
					t.Fatal(err)
				}
			}
			spec.Previous = &driver.ReplacementInventory{Earlier: []driver.InFlightWrite{{ResourceIdentity: driver.ResourceIdentity{CreateID: "initial"}}}}
			spec.CreateID, spec.ReinstallID = "", "next"
			if mode == "unknown" {
				spec.Previous.Earlier[0].CreateID = "another"
			}
			if mode == "wrong-id" {
				late.Spec.Template.Annotations[createAnnotation] = "different"
			}
			late.UID, late.ResourceVersion = "late", "21"
			cs.ClearActions()
			writes := 0
			var saved driver.Spec
			err = d.ReinstallTracked(ctx, spec, true, func(next driver.Spec) error {
				writes++
				if writes == 1 {
					switch mode {
					case "lookup-error":
						cs.PrependReactor("get", "deployments", func(ktesting.Action) (bool, runtime.Object, error) {
							return true, nil, apierrors.NewServiceUnavailable("retry")
						})
					case "not-yet-visible":
					default:
						if err := cs.Tracker().Create(appsv1.SchemeGroupVersion.WithResource("deployments"), late, "guests"); err != nil {
							return err
						}
					}
				}
				if writes == 2 && mode == "lost-checkpoint" {
					return errors.New("unavailable")
				}
				saved = next
				return nil
			})
			if mode == "adopt" || mode == "not-yet-visible" {
				if err != nil {
					t.Fatal(err)
				}
				if mode == "adopt" {
					if len(saved.Previous.Earlier) != 0 || saved.Previous.Resources[""].UID != "late" {
						t.Fatal("missing observed identity")
					}
				} else if len(saved.Previous.Earlier) != 1 {
					t.Fatal("lost earlier write")
				}
				return
			}
			if err == nil {
				t.Fatal("accepted unverified deployment")
			}
			if mode == "unknown" && writes != 0 {
				t.Fatal("persisted an unrelated object")
			}
			for _, a := range cs.Actions() {
				if a.GetVerb() != "get" {
					t.Fatal("mutated before verification", a.GetVerb())
				}
			}
			if mode == "lost-checkpoint" {
				if len(saved.Previous.Earlier) != 1 {
					t.Fatal("changed the durable checkpoint")
				}
				if done, err := d.DestroyPending(ctx, saved); err != nil || !done {
					t.Fatal("cannot clean up earlier write", done, err)
				}
			}
		})
	}
}

func TestDeleteConfirmationBeforeMutation(t *testing.T) {
	for _, mode := range []string{"initial", "replacement", "earlier"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			d, cs, spec := boundGateway(t)
			if mode != "initial" {
				spec.CreateID, spec.ReinstallID = "", "attempt"
			}
			if _, err := d.Create(ctx, spec); err != nil {
				t.Fatal(err)
			}
			if mode == "replacement" {
				spec.Previous = &driver.ReplacementInventory{}
			}
			if mode == "earlier" {
				objects, err := d.replacementObjects(ctx, spec.ID)
				if err != nil {
					t.Fatal(err)
				}
				spec.Previous = &driver.ReplacementInventory{Resources: map[string]driver.ResourceIdentity{secretResource: identity(objects[secretResource]), volumeResource: identity(objects[volumeResource])},
					Earlier: []driver.InFlightWrite{{ResourceIdentity: driver.ResourceIdentity{ReinstallID: "attempt"}}}}
				spec.ReinstallID, spec.PendingResource = "newer", removingOriginal
			}
			cs.ClearActions()
			reject := errors.New("checkpoint was not persisted")
			if _, err := d.DestroyPendingTracked(ctx, spec, func(driver.Spec) error { return reject }); !errors.Is(err, reject) {
				t.Fatal("ignored persistence failure", err)
			}
			for _, a := range cs.Actions() {
				if a.GetVerb() == "delete" {
					t.Fatal("deleted evidence before persistence")
				}
			}
			var observed driver.Spec
			if done, err := d.DestroyPendingTracked(ctx, spec, func(s driver.Spec) error { observed = s; return nil }); err != nil || !done {
				t.Fatal("missed confirmation", err)
			}
			if mode == "earlier" {
				if len(observed.Previous.Earlier) != 0 || len(spec.Previous.Earlier) != 1 {
					t.Fatal("incorrect earlier write retirement")
				}
			} else if !observed.DeleteConfirmed {
				t.Fatal("unconfirmed current write")
			}
			// A later cleanup step can fail even after the workload disappeared.
			if done, err := d.DestroyPendingTracked(ctx, observed, func(driver.Spec) error { return reject }); err != nil || !done {
				t.Fatal("waited for the same write twice", err)
			}
		})
	}
}
