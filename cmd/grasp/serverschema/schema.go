// Package serverschema combines the selected table providers and seeds.
package serverschema

import "github.com/cocofhu/grasp/plugins/storage/database"

// Pin both sides of each reviewed full-product transition. A different
// plugin selection must not inherit the ability to open a prior installation.
const (
	rc1                     = "b5d10fd23599ff81e5a38730704da9fbb03011764072cafa283e99e1b1ebbe9a"
	sharedAgentProduct      = "2fff8fb6fdcc8e1bbaf1a1d92107dfc36719b81830a27d97ff091cb0abd5f255"
	independentAgentProduct = "de4e0e809b4233267e0765c765e06383015514c13532a9703585fc5cdc59da04"
	previewRemovalProduct   = "706314635914125c51a1085ac9184c48a52487a3e6bdf64f1e54b773bddda607"
	projectRenameProduct    = "3a5bc9cf2dab0e4fb248cca70b1d933316ba8c36dcf5b1917f0e27b2d0ef7f40"
)

// Adding PATCH /projects/:projectId preserves the schema of each shipped
// profile. Only allow the exact predecessor of the selected profile.
func projectRenamePredecessor(product string) string {
	const (
		projectRenameMinimal     = "2ee4f31bf692f567bd332220202d2b8d11382ab62e820268c646548f21b2c4d8"
		projectRenameDevelopment = "a0899a470b894f88326690358c0f2a96f1b6b5d91c4b4de6a3053b0eae22d415"
		projectRenameHeadless    = "fe2d4146629cf7e89d30b7dd9e510f232325a520b7b10d5c368019d20725bd28"
		projectRenameDiagrams    = "d550c2ad1cd50e940752ce45886fa111c14bbe4ccc86d24febac0ce481ffffe2"
	)
	switch product {
	case projectRenameProduct:
		return previewRemovalProduct
	case projectRenameMinimal:
		return "c835968e71a434fef3f3885a9b5c2fc071402c5ce2330dc1210c6cee477b09fa"
	case projectRenameDevelopment:
		return "d770423a1975bfbd0eb34f4f71a315824d2f32e5a9d3bfe860674dcbeec2c3f7"
	case projectRenameHeadless:
		return "d46923ed46a3421ede188edd23e047823fb07c4230ffb10a70c20177a64f6f5e"
	case projectRenameDiagrams:
		return "e328edf49fcb4f3e634b2c4924b75ffea2e5fe45d379c1e27d902d02cfbfacb1"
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
	if ProductID == independentAgentProduct {
		return schema.WithPreviousProduct(sharedAgentProduct)
	}
	// Preview removal and project rename both preserve the 56-table schema.
	if ProductID == previewRemovalProduct || ProductID == projectRenameProduct {
		return schema.WithPreviousProduct(independentAgentProduct).WithPreviousProduct(sharedAgentProduct)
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
	if ProductID == previewRemovalProduct || ProductID == projectRenameProduct {
		sources[independentAgentProduct] = []string{}
	}
	return sources
}
