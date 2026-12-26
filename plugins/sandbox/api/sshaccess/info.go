package sshaccess

// Info is the connection data users need for the SSH gateway.
type Info struct {
	PublicHost         string
	PublicPort         int
	HostKeyFingerprint string
	AdminsOnly         bool
}

// Gateway reports nil before startup and after shutdown.
type Gateway interface {
	Info() *Info
}
