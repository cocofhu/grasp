//go:build !cgo

package databasetest

// The SQLite driver returns a missing-CGO error in this build.
func sqliteBusy(error) bool { return false }
