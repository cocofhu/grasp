package modelconfigtest

import "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"

// CredentialConnection returns the shared provider fixture for a saved credential.
func CredentialConnection(key string) modelrouting.Connection {
	return modelrouting.Connection{Name: "DeepSeek team", ProviderID: "deepseek", Protocol: modelrouting.ProtocolChat, BaseURL: "https://api.deepseek.com/v1/", CredentialID: key, Models: []modelrouting.Model{{ID: "vendor/model-with/slashes", Input: []string{"text"}, ContextWindow: 128000, MaxTokens: 8192}}}
}
