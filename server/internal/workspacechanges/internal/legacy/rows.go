package legacy

import rows "github.com/cocofhu/grasp/internal/workspacechanges/internal/store"

type WorkspaceChangeBaseline = rows.WorkspaceChangeBaseline
type WorkspaceChangeTree = rows.WorkspaceChangeTree
type WorkspaceChangeSnapshot = rows.WorkspaceChangeSnapshot
type WorkspaceChangeRepository = rows.WorkspaceChangeRepository
type WorkspaceChangePath = rows.WorkspaceChangePath
type WorkspaceChangeContent = rows.WorkspaceChangeContent
type WorkspaceChangeGarbage = rows.WorkspaceChangeGarbage

func Tables() []any {
	return []any{&rows.WorkspaceChangeBaseline{}, &rows.WorkspaceChangeSnapshot{}, &rows.WorkspaceChangeContent{}, &rows.WorkspaceChangeGarbage{}}
}
