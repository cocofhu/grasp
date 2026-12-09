//go:build !unix

package resident

import "testing"

func pinUmask(*testing.T) {}
