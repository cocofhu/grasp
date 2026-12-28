package workspace

import "path"

// GuestDir resolves a project location to its guest path. The project
// baseline has a dedicated mount. Task paths stay relative to workspace.
func GuestDir(workspace, location string) string {
	if location == "." {
		return path.Join(path.Dir(workspace), "source")
	}
	return path.Join(workspace, location)
}
