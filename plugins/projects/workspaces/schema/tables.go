// Package schema declares the project and workspace tables for a fresh installation.
package schema

import "github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"

func Tables() []any {
	return []any{&store.Project{}, &store.TaskSpace{}, &store.ProjectMember{}, &store.ProjectLifecycle{}}
}
