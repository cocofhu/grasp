package services

import (
	"github.com/cocofhu/grasp/internal/codexlogin"
	"github.com/cocofhu/grasp/internal/runtime"
)

type CodexLoginManagerConfig = codexlogin.Config

func NewCodexLoginManager(creds *CredentialService, hub *runtime.CodexLoginHub, cfg CodexLoginManagerConfig) *codexlogin.Module {
	return codexlogin.New(creds, hub, cfg)
}
