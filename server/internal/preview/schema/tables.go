package schema

import "github.com/cocofhu/grasp/internal/preview/internal/store"

// LiveSession is the registration at the historical Live session position.
func LiveSession() any { return &store.LiveSession{} }
