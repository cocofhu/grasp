package handlers

import (
	"time"

	"github.com/gorilla/websocket"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

// chatWriteWait bounds a data frame so a peer that stops reading cannot pin the
// subscription pump. Tests may shorten it. Ping uses the same bound.
var chatWriteWait = conversationWriteWait

func writeChatJSON(conn *websocket.Conn, v any) error {
	_ = conn.SetWriteDeadline(time.Now().Add(chatWriteWait))
	defer func() { _ = conn.SetWriteDeadline(time.Time{}) }()
	return conn.WriteJSON(v)
}

// An ordinary unsubscribe interrupts even a blocked write. A final event
// instead signals an orderly shutdown after the last frame reaches the socket.
func pumpChatSubscription(conn *websocket.Conn, ch <-chan turnqueue.Event, write func(any) error, ping <-chan time.Time, stop <-chan struct{}) {
	defer func() { _ = conn.Close() }()
	// Bound lookahead while a frame is in flight. If a subscriber falls
	// behind, the upstream stream applies its usual reconnect/replay policy.
	const maxPending = 64
	var pending []turnqueue.Event
	heartbeat := func() error {
		return conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(chatWriteWait))
	}
	var writing chan error
	var drainDeadline <-chan time.Time
	enqueue := func(ev turnqueue.Event) {
		pending = append(pending, ev)
		if ev.Final {
			// The stream closes immediately after the terminal frame. Stop
			// reading it so the close cannot overtake this or an earlier write.
			ch = nil
			drainDeadline = time.After(chatWriteWait)
		}
	}
	for {
		if writing == nil && len(pending) > 0 {
			// Service a due heartbeat between bounded writes, even during
			// a long replay. The peer needs a ping to extend its read deadline.
			select {
			case <-stop:
				return
			case <-ping:
				if heartbeat() != nil {
					return
				}
			default:
			}
			ev := pending[0]
			pending[0] = turnqueue.Event{}
			pending = pending[1:]
			writing = make(chan error, 1)
			frame := ev.Frame()
			done := writing
			_ = conn.SetWriteDeadline(time.Now().Add(chatWriteWait))
			go func() {
				done <- write(frame)
			}()
			continue
		}
		if writing != nil {
			next := ch
			if len(pending) >= maxPending {
				next = nil
			}
			select {
			case <-stop:
				return
			case <-drainDeadline:
				return
			case err := <-writing:
				writing = nil
				_ = conn.SetWriteDeadline(time.Time{})
				if err != nil {
					return
				}
			case ev, ok := <-next:
				if !ok {
					return
				}
				enqueue(ev)
			}
			continue
		}
		if drainDeadline != nil {
			return
		}
		select {
		case <-stop:
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			enqueue(ev)
		case <-ping:
			if heartbeat() != nil {
				return
			}
		}
	}
}
