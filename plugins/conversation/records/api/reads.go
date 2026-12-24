package api

import "github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"

// EnvEntry is one injected env key and where it came from.
type EnvEntry struct {
	Key    string            `json:"key"`
	Source envauth.EnvSource `json:"source"`
}

// ReferencePageSize is the number of sessions in one reference search page.
const ReferencePageSize = 20
