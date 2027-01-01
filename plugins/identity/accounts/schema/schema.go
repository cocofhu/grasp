// Package schema registers the persistent account tables.
package schema

import "github.com/cocofhu/grasp/plugins/identity/accounts/internal/store"

// Tables returns the accounts, sessions and SSH keys.
func Tables() []any {
	return []any{&store.Account{}, &store.Session{}, &store.UserSSHKey{}}
}
