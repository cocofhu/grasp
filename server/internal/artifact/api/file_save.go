package api

import "context"

// FileWorkflowReader reads attribution for a newly created file record.
type FileWorkflowReader func(ctx context.Context, runID string) (workflowID, workflowName string, err error)

// FileRevisionWriter writes artifact records after the namespace is locked.
type FileRevisionWriter interface {
	WriteFileRevision(ctx context.Context, readWorkflow FileWorkflowReader) error
}

// FileSaveTransaction locks the namespace and calls its writer in one transaction.
type FileSaveTransaction interface {
	SaveFileRevision(ctx context.Context, runID string, write FileRevisionWriter) error
}
