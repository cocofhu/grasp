package link

// ManagedRequest addresses a single foreground process by receipt. Epoch
// fences delayed start calls after a fresh Runner replaces the previous one.
type ManagedRequest struct {
	Modes                          map[string]string `json:",omitempty"`
	LogRunID                       string            `json:",omitempty"`
	ServiceID, RunID, Epoch        string
	Start, Stop, Logs              bool
	Revision                       uint64
	Repository, Directory, Command string
	Port                           int
	HealthPath                     string
	Cursor                         int64
}

type ManagedRun struct {
	RunID   string
	Version uint64
}

type ManagedResult struct {
	SupportsModes                  bool
	LogRunID                       string       `json:",omitempty"`
	RecentRuns                     []ManagedRun `json:",omitempty"`
	Epoch, RunID                   string
	Running, Ready, Exited, Failed bool
	Log                            string
	Next                           int64
	Gap                            bool
}

// ManagedModes restricts a saved environment reference to application
// modes. Both ends enforce the list. No free-form values or credentials
// from the sandbox configuration may be forwarded to a command.
func ManagedModes(env map[string]string) map[string]string {
	var modes map[string]string
	for _, key := range []string{"NODE_ENV", "APP_ENV", "RAILS_ENV", "RACK_ENV"} {
		switch env[key] {
		case "production", "development", "test", "staging", "preview":
			if modes == nil {
				modes = make(map[string]string)
			}
			modes[key] = env[key]
		}
	}
	return modes
}
