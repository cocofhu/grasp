package gateway

// withDefaultMemory fills MemoryMB from the startup configuration when the caller
// did not pick one. The input is never mutated.
func withDefaultMemory(r *GWResources, mb int) *GWResources {
	if mb <= 0 || (r != nil && r.MemoryMB > 0) {
		return r
	}
	out := GWResources{}
	if r != nil {
		out = *r
	}
	out.MemoryMB = int64(mb)
	return &out
}
