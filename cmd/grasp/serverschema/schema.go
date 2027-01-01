// Package serverschema combines the selected table providers and seeds.
package serverschema

import "github.com/cocofhu/grasp/plugins/storage/database"

// Pin both sides of each reviewed full-product transition. A different
// plugin selection must not inherit the ability to open a prior installation.
const (
	rc1                     = "b5d10fd23599ff81e5a38730704da9fbb03011764072cafa283e99e1b1ebbe9a"
	sharedAgentProduct      = "2fff8fb6fdcc8e1bbaf1a1d92107dfc36719b81830a27d97ff091cb0abd5f255"
	independentAgentProduct = "de4e0e809b4233267e0765c765e06383015514c13532a9703585fc5cdc59da04"
	projectRenameProduct    = "2179fb3c0afe6688094f00e4dcd342bdaf7b0aa1b425386e596fe94e0c63b9f2"
)

// Adding PATCH /projects/:projectId preserves the schema of each shipped
// profile. Only allow the exact predecessor of the selected profile.
func projectRenamePredecessor(product string) string {
	const (
		projectRenameMinimal     = "38f8d3d93c75660e8d0fe4416b02cfc57ae26b09da907018118d7cd166dfdaae"
		projectRenameDevelopment = "068b85209705c4b86865d9f4c258e809ecc8c4970dc1fcc5b4b1d61d51d4d375"
		projectRenameHeadless    = "85cdad91bb7e9cdcc286928aaad6dcb5f12ccdfef60f34326f551ebc2f9b1b2a"
		projectRenameDiagrams    = "ce6a3189eee444f3c7a92fa1893eaee433414aa6060c571f2725588ca3c14980"
	)
	switch product {
	case projectRenameProduct:
		return independentAgentProduct
	case projectRenameMinimal:
		return "7d47334110c5835922f77a32beedc0c47ffec19b1a85722efc72456b9afd3136"
	case projectRenameDevelopment:
		return "89902e21b4915053ade45dd9bc0c34dce5ce977e581e138ee4f034abc8b677e7"
	case projectRenameHeadless:
		return "1d6e8c05e0d0a8a127c5a021f7785cc8897681164ca7a677dbc7afb09b6a9c17"
	case projectRenameDiagrams:
		return "70ee3936f2dfe8267288327ead0fedc8460c32a46eb795029c5d1541276f5365"
	}
	return ""
}

// New supplies the same contract to the server and offline commands.
func New() *database.Schema {
	schema := database.NewSchema(ProductID, Tables(), SeedInstallation, TenantID)
	// The full RC1 product differs only by the additive workspace rename
	// route. Pin both ends so a future contract change cannot inherit this.
	const rename = "8729584a7e3fdebb7207ceb9f74ad3a49d95bda4d6b2fc6a6670d36410851526"
	if ProductID == rename {
		return schema.WithPreviousProduct(rc1)
	}
	if prior := projectRenamePredecessor(ProductID); prior != "" {
		schema = schema.WithPreviousProduct(prior)
	}
	// The 56-table predecessor can coexist during rollout. Opening it
	// verifies the entire catalog without changing its bootstrap record.
	if ProductID == independentAgentProduct || ProductID == projectRenameProduct {
		return schema.WithPreviousProduct(sharedAgentProduct)
	}
	return schema
}

// ProjectUpgradeSources lists additive transitions. The 55-table source
// shares an ID with the identical-schema predecessor accepted by New.
func ProjectUpgradeSources() map[string][]string {
	additions := []string{"project_members", "preview_shots", "preview_policies", "sandbox_metric_buckets", "sandbox_project_services", "project_lifecycles"}
	sources := map[string][]string{
		"e301d05351109557347f540c2b57dc5610f2bc740e23c4d1a9db428744c181aa": {},
		"19a1f72476121a89d6af7b3c053054e70a1c33d9406a419831183c9cc6811d98": {"project_lifecycles"},
		"d47531327632776fb53727b19ff13483e9ab9c1a1ca5960061f3c626c26e6b7a": {"sandbox_project_services", "project_lifecycles"},
		"4d8bccad51f1feba4d69525eaec04a6c89a6df513a34d39d5a9ec1795bfe10b1": {"sandbox_metric_buckets", "sandbox_project_services", "project_lifecycles"},
		"fc792f436e7e2c665ee322ef12fd3c1079c1e755352c445aa068e445987b5b76": {"preview_shots", "preview_policies", "sandbox_metric_buckets", "sandbox_project_services", "project_lifecycles"},
		"1c352b3f4b67f66acea9a5d37c219f5247588d8f279dec32355ff50c9dea5162": {"preview_shots", "preview_policies", "sandbox_metric_buckets", "sandbox_project_services", "project_lifecycles"},
		rc1: additions,
		"8729584a7e3fdebb7207ceb9f74ad3a49d95bda4d6b2fc6a6670d36410851526": additions,
		"2eb8502ca7032e76954d054422bb5e6f9ec82702cb3c05000a4819baa596450a": additions,
	}
	for product, missing := range sources {
		sources[product] = append(missing, "conversation_senders", "preview_shot_cleanups", "preview_access_grants", "conversation_auto_titles")
	}
	sources[sharedAgentProduct] = []string{"conversation_auto_titles"}
	if prior := projectRenamePredecessor(ProductID); prior != "" {
		sources[prior] = []string{}
	}
	return sources
}
