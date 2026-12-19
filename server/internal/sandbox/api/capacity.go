// Package api defines inputs and shared values for the Sandbox domain.
package api

import "errors"

// ErrCapacity matches a reservation rejected by the shared sandbox limit.
var ErrCapacity = errors.New("sandbox capacity full")
