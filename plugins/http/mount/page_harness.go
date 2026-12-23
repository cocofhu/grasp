package mount

// PageHarness is a build-time contribution. The HTTP edge inserts Head on
// path previews and serves Script on the registered preview origin.
type PageHarness struct {
	Head   string
	Script []byte
}
