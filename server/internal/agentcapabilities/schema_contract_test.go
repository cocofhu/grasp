package agentcapabilities

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
)

func TestSchemaContracts(t *testing.T) {
	for _, l := range lang.Supported {
		for _, s := range []string{SchemaClarifiedRequirement, SchemaPlan, SchemaResearch, SchemaRootCause,
			SchemaImplementationResult, SchemaTestResult, SchemaReview, SchemaMergeRequest, SchemaPreflight, SchemaPage} {
			if strings.TrimSpace(SchemaContract(l, s)) == "" {
				t.Errorf("%s: schema %s has no contract", l, s)
			}
		}
		if SchemaContract(l, "nope") != "" {
			t.Errorf("%s: unknown schema must have no contract", l)
		}
	}
}
