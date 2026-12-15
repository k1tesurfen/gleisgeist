package events

import "testing"

func TestBusCoalesces(t *testing.T) {
	b := NewBus()
	ch, cancel := b.Subscribe()
	b.Publish()
	b.Publish()
	<-ch
	select {
	case <-ch:
		t.Fatal("second signal should have coalesced")
	default:
	}
	cancel()
	b.Publish() // no panic, no block after cancel
}
