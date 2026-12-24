package databasetest

import (
	"fmt"
	"reflect"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// Tables includes all repository schemas regardless of the active build profile.
func Tables() []any {
	var all []any
	visitSchemas(func(_ string, rows []any) { all = append(all, rows...) })
	return all
}

// AssignTables derives registration ownership independently of the declaration
// package. A module cannot register another module's type as its own.
func AssignTables(a buildmanifest.Architecture) error {
	var problem error
	seen := map[string]string{}
	visitSchemas(func(dir string, rows []any) {
		if problem != nil {
			return
		}
		owner := a.PackageOwner(dir)
		if owner == "" {
			problem = fmt.Errorf("%s: schema has no module", dir)
			return
		}
		mod := a.Modules[owner]
		for _, row := range rows {
			name := reflect.TypeOf(row).Elem().Name()
			if prev := seen[name]; prev != "" {
				problem = fmt.Errorf("duplicate table %s in %s and %s", name, prev, dir)
				return
			}
			seen[name] = dir
			mod.Tables = append(mod.Tables, name)
		}
		a.Modules[owner] = mod
	})
	return problem
}
