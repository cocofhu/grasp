package sandboxops

import (
	"errors"
	"fmt"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/models"
	runapi "github.com/cocofhu/grasp/internal/run/api"
	"github.com/cocofhu/grasp/internal/runtime"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

type runRecoveryReader interface {
	Run(runID, nodeID, profile string) (runapi.SandboxRecoveryRun, error)
	Vars(runID string) (map[string]any, error)
	Route(runID, nodeID string) (runapi.SandboxRecoveryRoute, error)
}

// RunRecoveryAgent is the Agent configuration selected for an applied visit.
type RunRecoveryAgent struct {
	Backend         clicatalog.Backend
	ConfigurationID string
}

// RunRecovery prepares the existing runtime provider's cold-start input.
type RunRecovery struct {
	read        runRecoveryReader
	selectAgent func(profile, configurationID string) (RunRecoveryAgent, error)
	build       runtime.SandboxRecoveryPreparer
}

func NewRunRecovery(read runRecoveryReader, selectAgent func(string, string) (RunRecoveryAgent, error), build runtime.SandboxRecoveryPreparer) *RunRecovery {
	return &RunRecovery{read: read, selectAgent: selectAgent, build: build}
}

func (r *RunRecovery) Prepare(target sandboxapi.RunRecoveryTarget) (sandbox.Spec, error) {
	run, err := r.read.Run(target.RunID, target.NodeID, target.Profile)
	if err != nil {
		return sandbox.Spec{}, fmt.Errorf("load recovery workflow: %w", err)
	}
	if run.Cancelled {
		return sandbox.Spec{}, errors.New("workflow has been cancelled")
	}
	node := run.Node
	if node == nil {
		return sandbox.Spec{}, errors.New("workflow recovery node configuration is missing or changed")
	}
	vars, err := r.read.Vars(run.ID)
	if err != nil {
		return sandbox.Spec{}, err
	}
	req := runtime.NodeReq{
		RunID: run.ID, WorkflowID: run.WorkflowID, WorkflowName: run.WorkflowName,
		NodeID: node.ID, NodeType: node.Type, Token: target.Token, Config: node.Config,
		Vars: vars, Repos: runtimeRecoveryRepos(run.Repos), Caps: runtimeRecoveryCaps(node.Capabilities), Language: node.Language,
	}
	route, err := r.read.Route(run.ID, node.ID)
	if err != nil {
		return sandbox.Spec{}, err
	}
	if route.Applied {
		agent, err := r.selectAgent(target.Profile, route.ConfigurationID)
		if err != nil {
			return sandbox.Spec{}, err
		}
		req.ChatRoute = &runtime.ChatRoute{Set: true, Backend: agent.Backend,
			ConfigurationID: agent.ConfigurationID, ModelID: route.ModelID,
			ReasoningEffort: route.ReasoningEffort, ServiceTier: route.ServiceTier}
		req.AppliedRoute = req.ChatRoute
	}
	return r.build.PrepareSandboxRecovery(req)
}

func runtimeRecoveryRepos(repos []runapi.SandboxRecoveryRepo) []models.SessionRepo {
	if repos == nil {
		return nil
	}
	out := make([]models.SessionRepo, len(repos))
	for i, repo := range repos {
		out[i] = models.SessionRepo(repo)
	}
	return out
}

func runtimeRecoveryCaps(caps *runapi.SandboxRecoveryCapabilities) *models.AgentCapabilities {
	if caps == nil {
		return nil
	}
	out := &models.AgentCapabilities{
		Interaction: models.Interaction(caps.Interaction), Review: caps.Review, Tools: caps.Tools,
		Reads: caps.Reads, MaxRounds: caps.MaxRounds,
	}
	if caps.Writes != nil {
		out.Writes = make([]models.ProductWrite, len(caps.Writes))
		for i, write := range caps.Writes {
			out.Writes[i] = models.ProductWrite(write)
		}
	}
	return out
}
