// Package schema supplies the modelconfig table registrations for startup.
package schema

import "github.com/cocofhu/grasp/plugins/agent/modelconfig/internal/store"

func Tables() []any { return []any{&store.ModelConnection{}, &store.ModelConfiguration{}} }
