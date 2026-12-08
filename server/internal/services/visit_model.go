package services

import (
	"net/http"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/run/visitselection"
	"github.com/cocofhu/grasp/internal/visitmodel"
	"gorm.io/gorm"
)

type VisitModelChoice = visitmodel.VisitModelChoice

func visitModels(db *gorm.DB) visitmodel.Visits {
	return visitmodel.Visits{
		Store:         visitselection.New(db),
		Configuration: modelconfig.NewConfigurations(db).Get,
		Connection:    modelconfig.NewConnections(db).Get,
		ServiceTiers: func(configID, modelID string) []string {
			return configuredServiceTiers(db, configID, modelID)
		},
		ResolveServiceTier: resolveServiceTier,
	}
}

func visitGroup(db *gorm.DB, agent agentapi.Agent) visitmodel.SelectGroup {
	return func(id string) (visitmodel.SelectedGroup, error) {
		selected, err := selectSoloConfiguration(db, agent, id)
		if err != nil {
			return visitmodel.SelectedGroup{}, err
		}
		group := visitmodel.SelectedGroup{HasBinding: selected.ModelBinding != nil, Backend: selected.AcpBackend}
		if group.HasBinding {
			group.ConfigurationID = selected.ModelBinding.ConfigurationID
		}
		return group, nil
	}
}

// VisitModels binds a visit's model selection to the server's existing store.
type VisitModels struct{ db *gorm.DB }

func NewVisitModels(db *gorm.DB) VisitModels { return VisitModels{db: db} }

func (v VisitModels) Get(runID, nodeID string, iteration int) (VisitModelChoice, error) {
	choice, err := visitModels(v.db).Get(runID, nodeID, iteration)
	return choice, visitResponseError(err)
}

func (v VisitModels) Set(agent agentapi.Agent, runID, nodeID string, iteration int, configurationID, modelID, effort, serviceTier *string) (VisitModelChoice, error) {
	choice, err := visitModels(v.db).Set(visitGroup(v.db, agent), runID, nodeID, iteration, configurationID, modelID, effort, serviceTier)
	return choice, visitResponseError(err)
}

// visitResponseError projects application visit state onto the model API errors.
func visitResponseError(err error) error {
	switch err {
	case visitmodel.ErrVisitNotStarted:
		return soloErr(http.StatusNotFound, apperr.VisitNotStarted, "visit has no conversation yet")
	case visitmodel.ErrVisitEnded:
		return soloErr(http.StatusConflict, apperr.VisitEnded, "visit has ended")
	default:
		return err
	}
}

func AcceptVisitSelection(db *gorm.DB, agent agentapi.Agent, configurationID, modelID, effort string) (storedConfig, storedModel, storedEffort string, backend clicatalog.Backend, err error) {
	return visitModels(db).Accept(visitGroup(db, agent), configurationID, modelID, effort)
}
