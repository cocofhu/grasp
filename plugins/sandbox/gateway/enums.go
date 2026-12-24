package gateway

// Driver identifies a sandbox gateway driver known to the server.
//
//grasp:enum
type Driver string

const (
	DriverUnset      Driver = ""
	DriverE2B        Driver = "e2b"
	DriverDocker     Driver = "docker"
	DriverKubernetes Driver = "kubernetes"
)

// runtimeManifestField identifies the keys the server reads from a sandbox runtime manifest.
//
//grasp:enum
type runtimeManifestField string

const (
	manifestVersion  runtimeManifestField = "version"
	manifestArch     runtimeManifestField = "arch"
	manifestMinImage runtimeManifestField = "min_image"
)
