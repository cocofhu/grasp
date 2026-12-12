package engine

import (
	"testing"
)

func TestBroker(t *testing.T) {
	b := NewBroker()
	ch, unsub := b.Subscribe("r")
	b.Publish("r", []byte("hi"))
	select {
	case msg := <-ch:
		if string(msg) != "hi" {
			t.Errorf("got %q", msg)
		}
	default:
		t.Fatal("expected a delivered message")
	}
	b.Publish("other", []byte("x")) // no subscribers, must not panic
	unsub()
}
