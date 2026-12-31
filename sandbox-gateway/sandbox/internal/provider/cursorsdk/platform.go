package cursorsdk

import "encoding/json"

// Only the SDK send closure knows the binding. Capture its prompt callback
// synchronously on the event reader, then release the reader for cancellation,
// parallel calls and run_end. A stale reply has no recipient in the next send.
func (s *session) platformCall(raw json.RawMessage) {
	var req struct {
		Binding, Name string
		CallID        uint64
		Arguments     json.RawMessage
	}
	if json.Unmarshal(raw, &req) != nil || req.Binding == "" || req.CallID == 0 {
		return
	}
	s.mu.Lock()
	t := s.turn
	if t == nil || t.ended || t.binding != req.Binding || t.platform == nil {
		s.mu.Unlock()
		return
	}
	call := t.platform
	s.mu.Unlock()
	go func() {
		result := call(req.Name, req.Arguments)
		_ = s.proc.send(map[string]any{"type": "platform_result", "binding": req.Binding, "callId": req.CallID, "result": result})
	}()
}
