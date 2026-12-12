package agentcapabilities

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Platform prompt fragments are fixed protocol text in internal/prompts: an
// Agent's own behavior lives in its workspace (AGENTS.md + skills), while
// these describe the product schemas, tools and lifecycle the platform
// enforces. The runtime assembles them from the node goal and the Agent's
// capabilities, in the node's language.

var schemaContracts = map[string]prompts.Key{
	SchemaClarifiedRequirement: prompts.ContractSchemaClarifiedRequirement,
	SchemaPlan:                 prompts.ContractSchemaPlan,
	SchemaResearch:             prompts.ContractSchemaResearch,
	SchemaRootCause:            prompts.ContractSchemaRootCause,
	SchemaImplementationResult: prompts.ContractSchemaImplementationResult,
	SchemaTestResult:           prompts.ContractSchemaTestResult,
	SchemaReview:               prompts.ContractSchemaReview,
	SchemaMergeRequest:         prompts.ContractSchemaMergeRequest,
	SchemaPreflight:            prompts.ContractSchemaPreflight,
	SchemaPage:                 prompts.ContractSchemaPage,
}

// SchemaContract returns the field contract of a product schema ("" if unknown).
func SchemaContract(l lang.Tag, schema string) string {
	key, ok := schemaContracts[schema]
	if !ok {
		return ""
	}
	return prompts.Text(l, key, nil)
}
