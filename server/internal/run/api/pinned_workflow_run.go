package api

// PinnedWorkflowRun identifies a workflow run that referenced a Solo session.
type PinnedWorkflowRun struct {
	ID           string `json:"id"`
	WorkflowName string `json:"workflowName"`
}
