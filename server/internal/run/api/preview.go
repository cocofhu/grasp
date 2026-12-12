package api

// PreviewCatalog reads the original graph grant and the workflow identity of a run.
type PreviewCatalog interface {
	NodeCanPreview(runID, nodeID string) (bool, error)
	PreviewWorkflow(runID string) (workflowID, workflowName string, err error)
}
