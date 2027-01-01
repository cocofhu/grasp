package apperr

import "testing"

func TestDiagnosticReference(t *testing.T) {
	const sample = "private-marker"
	ref := DiagnosticRef(sample)
	if ref == sample || len(ref) != 24 || ref != DiagnosticRef(sample) || ref == DiagnosticRef(sample+"2") || DiagnosticRef("") != "" {
		t.Fatal("unsafe or unstable reference")
	}
}
