package link

// ManagedRequest addresses a single foreground process by receipt. Epoch
// fences delayed start calls after a fresh Runner replaces the previous one.
type ManagedRequest struct {
	ServiceID, RunID, Epoch        string
	Start, Stop, Logs              bool
	Revision                       uint64
	Repository, Directory, Command string
	Port                           int
	HealthPath                     string
	Cursor                         int64
}

type ManagedResult struct {
	Epoch, RunID                   string
	Running, Ready, Exited, Failed bool
	Log                            string
	Next                           int64
	Gap                            bool
}
