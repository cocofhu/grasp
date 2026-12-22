// Package schema supplies the modelconfig table registrations for startup.
package schema

import "github.com/cocofhu/grasp/internal/modelconfig/internal/store"

func Tables() []any { return []any{&store.ModelConnection{}, &store.ModelConfiguration{}} }
