//go:build !cgo

package database

// The SQLite driver returns a missing-CGO error in this build.
func sqliteBusy(error) bool { return false }
