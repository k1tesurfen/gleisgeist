// Package events is a tiny in-process notification bus: "new data arrived".
package events

import "sync"

// Bus notifies subscribers. Notifications coalesce: a slow subscriber sees at most one pending signal.
type Bus struct {
	mu   sync.Mutex
	subs map[chan struct{}]struct{}
}

func NewBus() *Bus { return &Bus{subs: map[chan struct{}]struct{}{}} }

// Subscribe returns a channel that receives a signal after each Publish, and a cancel function.
func (b *Bus) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
	}
}

// Publish signals all subscribers without blocking.
func (b *Bus) Publish() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
