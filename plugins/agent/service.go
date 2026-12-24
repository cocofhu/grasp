// Package agent owns agent profiles, grants, model configuration and onboarding.
package agent

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/onboarding"
	"github.com/cocofhu/grasp/plugins/agent/opencodecatalog"
	config "github.com/cocofhu/grasp/plugins/agent/settings"
)

type Service struct {
	Credentials *credential.Service
	Catalog     *agentcatalog.Service
	Shared      *agentcatalog.Shared
	Models      *modelconfig.Module
	OpenCode    *opencodecatalog.Store
	Onboarding  *onboarding.Service
}

type Storage interface{ Database() *gorm.DB }

func New(ctx context.Context, cfg config.Config, storage Storage) (*Service, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s := &Service{
		Models:   modelconfig.New(storage.Database(), lifecycle.NewConnectionWriter(storage.Database())),
		Shared:   agentcatalog.NewShared(cfg.SharedAgentRoot),
		OpenCode: opencodecatalog.New(cfg.OpenCodeCatalogURL),
	}
	db := storage.Database()
	removal := lifecycle.NewCredentialRemoval(db, credential.NewRemoval(db), modelconfig.DeleteConnectionsForCredential)
	s.Credentials = credential.New(db, removal.RemoveCredential)
	if err := s.Credentials.BindSecretsKey(ctx); err != nil {
		return nil, err
	}
	s.Catalog = agentcatalog.New(cfg.ProfilesRoot, agentcatalog.Options{
		Shared: s.Shared, ValidateCapabilities: grants.Validate,
		ResolveModelConfiguration: s.resolveModelConfiguration,
		ValidateModelBinding: func(backend string, binding *modelrouting.AgentBinding) error {
			_, err := s.ResolveModelBinding(backend, binding)
			return err
		},
	})
	models := onboarding.NewModelSelection(s.Models.Configurations, s.Models.Connections.ResolveConfiguration)
	s.Onboarding = onboarding.New(s.Catalog, s.Shared, models)
	return s, nil
}

func (s *Service) ResolveGitValue(id string) (envauth.GitCredentialValue, bool) {
	return s.Credentials.ResolveGitValue(id)
}

func (s *Service) ResolveModelBinding(backend string, binding *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
	if err := modelrouting.ValidateConfigurationReference(binding); err != nil {
		return modelrouting.Resolved{}, err
	}
	return s.Models.Connections.ResolveConfiguration(backend, *binding)
}

func (s *Service) resolveModelConfiguration(binding *modelrouting.AgentBinding) (string, error) {
	if err := modelrouting.ValidateConfigurationReference(binding); err != nil {
		return "", err
	}
	configuration, err := s.Models.Configurations.Get(binding.ConfigurationID)
	if err != nil {
		return "", err
	}
	_, err = s.ResolveModelBinding(string(configuration.Backend), binding)
	return string(configuration.Backend), err
}
