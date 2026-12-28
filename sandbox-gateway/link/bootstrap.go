package link

import "time"

// Bootstrap is a control-only handoff. Token authorizes the Gateway to read
// these references from the internal bundle reader, never the guest.
type Bootstrap struct {
	Grant string     `json:"grant"`
	Token string     `json:"token"`
	Until time.Time  `json:"until"`
	Files []BootFile `json:"files"`
}

// BootFile pins the compressed bytes and their purpose within one batch.
type BootFile struct {
	Role        string `json:"role"`
	Digest      string `json:"sha256"`
	Size        int64  `json:"size"`
	Destination string `json:"destination,omitempty"`
}

const (
	BootRuntime  = "runtime"
	BootGit      = "git"
	BootConfig   = "config"
	BootReadPath = "/internal/bootstrap/"
)
