package api

import "github.com/cocofhu/grasp/internal/envauth"

// PendingTurnSurface identifies Solo's persisted turns across process restarts.
const PendingTurnSurface = "solo"

// EnvEntry is one injected env key and where it came from.
type EnvEntry struct {
	Key    string            `json:"key"`
	Source envauth.EnvSource `json:"source"`
}

// ReferencePageSize is the number of sessions in one reference search page.
const ReferencePageSize = 20
