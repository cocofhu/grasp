package record

import "time"

// BundleGrant pins the authorized archive digests and lengths to one launch.
// Only the hash of the bearer and its allocation binding is persisted.
type BundleGrant struct {
	Authorization string           `json:"authorization"`
	Until         time.Time        `json:"until"`
	Sizes         map[string]int64 `json:"sizes"`
}

// BundleSet contains one temporary grant and the references in input order.
type BundleSet struct {
	Until time.Time
	Grant string
	Token string `json:"-"`
	Refs  []string
}
