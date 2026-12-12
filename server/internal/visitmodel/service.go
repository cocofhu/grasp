package visitmodel

import (
	"net/http"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/run/visitselection"
	"gorm.io/gorm"
)

func newVisits(db *gorm.DB) Visits {
	return Visits{
		Store:         visitselection.New(db),
		Configuration: modelconfig.NewConfigurations(db).Get,
		Connection:    modelconfig.NewConnections(db).Get,
		ServiceTiers: func(configID, modelID string) []string {
			return ConfiguredServiceTiers(db, configID, modelID)
		},
		ResolveServiceTier: ResolveServiceTier,
	}
}

func visitGroup(db *gorm.DB, agent agentapi.Agent) SelectGroup {
	return func(id string) (SelectedGroup, error) {
		selected, err := SelectConfiguration(db, agent, id)
		if err != nil {
			return SelectedGroup{}, err
		}
		group := SelectedGroup{HasBinding: selected.ModelBinding != nil, Backend: selected.AcpBackend}
		if group.HasBinding {
			group.ConfigurationID = selected.ModelBinding.ConfigurationID
		}
		return group, nil
	}
}

// Service binds a visit's model selection to the saved Run conversations.
type Service struct {
	db     *gorm.DB
	visits Visits
}

func New(db *gorm.DB) Service { return Service{db: db, visits: newVisits(db)} }

func (v Service) Get(runID, nodeID string, iteration int) (VisitModelChoice, error) {
	choice, err := v.visits.Get(runID, nodeID, iteration)
	return choice, visitResponseError(err)
}

func (v Service) Set(agent agentapi.Agent, runID, nodeID string, iteration int, configurationID, modelID, effort, serviceTier *string) (VisitModelChoice, error) {
	choice, err := v.visits.Set(visitGroup(v.db, agent), runID, nodeID, iteration, configurationID, modelID, effort, serviceTier)
	return choice, visitResponseError(err)
}

// visitResponseError projects application visit state onto the model API errors.
func visitResponseError(err error) error {
	switch err {
	case ErrVisitNotStarted:
		return apperr.New(http.StatusNotFound, apperr.VisitNotStarted, "visit has no conversation yet", nil)
	case ErrVisitEnded:
		return apperr.NewVisitEnded("visit has ended")
	default:
		return err
	}
}

func (v Service) Accept(agent agentapi.Agent, configurationID, modelID, effort string) (storedConfig, storedModel, storedEffort string, backend clicatalog.Backend, err error) {
	return v.visits.Accept(visitGroup(v.db, agent), configurationID, modelID, effort)
}
