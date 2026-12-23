package redis

// Signals exposes only lossy notifications. The service owns the connection.
type Signals interface {
	Notify(string)
	Watch(string) (<-chan struct{}, func())
}

type Outputs struct {
	Wakeups Signals `cap:"queue.wakeups"`
}

// Outputs is called once after successful construction.
func (s *Service) Outputs() Outputs { return Outputs{Wakeups: s} }
