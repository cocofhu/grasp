package apperr

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/kernel/i18n"
)

func TestCatalogAndResponse(t *testing.T) {
	definitions.mu.RLock()
	codes := slices.Collect(maps.Keys(definitions.byCode))
	definitions.mu.RUnlock()
	if !slices.Contains(codes, ResourceNotFound) {
		t.Fatal("missing ResourceNotFound")
	}
	for _, c := range codes {
		if !Registered(c) || !c.Kind().valid() || c.ID() == "" {
			t.Fatalf("incomplete metadata for %s", c)
		}
	}
	if Registered("unlisted") || Code("unlisted").Kind() != "" {
		t.Fatal("unknown error was registered")
	}

	nested := New(404, ResourceNotFound, "not found", nil)
	failure := Wrap(nested, 409, RequestConflict, "conflict", map[string]any{"detail": Param(nested)})
	body, err := json.Marshal(failure.Response(i18n.EN))
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		ID      string
		Kind    Kind
		Code    Code
		Message string
		Params  map[string]Response
	}
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatal(err)
	}
	if response.Code != RequestConflict || response.ID != "Kernel.Conflict" || response.Kind != KindConflict || response.Message != "conflict" {
		t.Fatalf("outer error lost metadata: %s", body)
	}
	if d := response.Params["detail"]; d.Code != ResourceNotFound || d.ID != "Kernel.NotFound" || d.Kind != KindNotFound || d.Message != "not found" {
		t.Fatalf("nested error lost metadata: %s", body)
	}
}

func TestWrappedAndJoinedCauses(t *testing.T) {
	cause := errors.New("cause")
	wrapped := fmt.Errorf("outer: %w", Wrap(cause, 400, InvalidRequestBody, "invalid body", nil))
	joined := errors.Join(New(409, RequestConflict, "conflict", nil), wrapped)
	if !errors.Is(joined, cause) || !IsCode(joined, InvalidRequestBody) || !IsCode(joined, RequestConflict) {
		t.Fatalf("lost a cause: %v", joined)
	}
	if IsCode(joined, RequestInvalid) || IsCode(joined, ResourceNotFound) || IsCode(nil, RequestFailed) || IsCode(joined, "") {
		t.Fatal("matched unrelated code")
	}
}

func TestRegistryRejectsInvalidAndDuplicateDeclarations(t *testing.T) {
	r := registry{byCode: map[Code]definition{}, byID: map[string]Code{}}
	r.add("example", "Example.One", KindConflict)
	r.add("Example.NotFound", "Example.NotFound", KindNotFound)
	for _, run := range []func(){
		func() { r.add("example", "Example.Two", KindConflict) },
		func() { r.add("other", "Example.One", KindConflict) },
		func() { r.add("other", "Example.Two", "Unrecognized") },
		func() { r.add("invalid.code", "Example.Two", KindConflict) },
		func() { r.add("Another.Failure", "Example.Two", KindConflict) },
		func() { r.add("other", "NoOwner", KindConflict) },
		func() { MustRegister("reserved", "Kernel.Other", KindConflict) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("invalid registration succeeded")
				}
			}()
			run()
		}()
	}
	if len(r.byCode) != 2 || len(r.byID) != 2 {
		t.Fatal("partial entry leaked after conflict")
	}
}

func TestConcurrentRegistration(t *testing.T) {
	r := registry{byCode: map[Code]definition{}, byID: map[string]Code{}}
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			r.add(Code(fmt.Sprintf("example_%d", i)), fmt.Sprintf("Example.Code%d", i), KindConflict)
		})
	}
	wg.Wait()
	if len(r.byCode) != 12 || len(r.byID) != 12 {
		t.Fatal("lost entries")
	}
}
