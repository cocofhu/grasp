package kubernetes

import (
	"context"
	"errors"
	"slices"
	"testing"

	"sandbox-gateway/internal/driver"

	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ktesting "k8s.io/client-go/testing"
)

func TestReinstallCheckpointsFenceCleanup(t *testing.T) {
	steps := []string{removingOriginal, secretResource, volumeResource, ""}
	for _, limit := range []int{0, 1, 2, 3, 4} {
		t.Run([]string{"before-delete", "before-secret", "before-volume", "before-deployment", "completed"}[limit], func(t *testing.T) {
			ctx := t.Context()
			d, cs, spec := boundGateway(t)
			if _, err := d.Create(ctx, spec); err != nil {
				t.Fatal(err)
			}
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
			d, cs, spec := boundGateway(t)
			if _, err := d.Create(ctx, spec); err != nil {
				t.Fatal(err)
			}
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

func TestReinstallSecretTimeoutSeparatesCreateAndUpdate(t *testing.T) {
	for _, verb := range []string{"create", "update"} {
		t.Run(verb, func(t *testing.T) {
			ctx := t.Context()
			d, cs, spec := boundGateway(t)
			if _, err := d.Create(ctx, spec); err != nil {
				t.Fatal(err)
			}
			secrets := cs.CoreV1().Secrets("guests")
			sec, err := secrets.Get(ctx, d.secretName(spec.ID), metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			sec.UID, sec.ResourceVersion = "original", "8"
			if _, err := secrets.Update(ctx, sec, metav1.UpdateOptions{}); err != nil {
				t.Fatal(err)
			}
			cs.PrependReactor(verb, secretResource, func(ktesting.Action) (bool, runtime.Object, error) { return true, nil, context.DeadlineExceeded })
			spec.CreateID, spec.ReinstallID = "", "replacement"
			var saved driver.Spec
			err = d.ReinstallTracked(ctx, spec, true, func(next driver.Spec) error { saved = next; return nil })
			var pending *driver.PendingWrite
			if !errors.As(err, &pending) || saved.PendingResource != secretResource {
				t.Fatal("lost pending Secret", err)
			}
			saved.PendingUID = pending.UID
			if verb == "update" {
				if found, err := d.CreateCommitted(ctx, saved); found || err != nil {
					t.Fatal("pre-update Secret confirmed the write", err)
				}
			}
			if found, err := d.DestroyPending(ctx, saved); found != (verb == "update") || err != nil {
				t.Fatal("wrong confirmation", found, err)
			}
			if rows, err := d.List(ctx); err != nil || len(rows) != 0 {
				t.Fatal("remaining original resources", err)
			}
		})
	}
}
