package telemetry

import (
	"sync"
)

// Event represents a real-time observability event broadcast over SSE.
type Event struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

// Bus is a lock-safe, non-blocking fan-out Pub/Sub bus for live dashboard telemetry.
type Bus struct {
	mu   sync.RWMutex
	subs map[chan Event]struct{}
}

func NewBus() *Bus {
	return &Bus{subs: make(map[chan Event]struct{})}
}

func (b *Bus) Subscribe(buffer int) (<-chan Event, func()) {
	if buffer <= 0 {
		buffer = 32
	}
	ch := make(chan Event, buffer)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()

	cancel := func() {
		b.mu.Lock()
		if _, ok := b.subs[ch]; ok {
			delete(b.subs, ch)
			close(ch)
		}
		b.mu.Unlock()
	}
	return ch, cancel
}

// Publish broadcasts an event without ever blocking slow consumers.
func (b *Bus) Publish(ev Event) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.subs {
		select {
		case ch <- ev:
		default:
			// Drop oldest or skip for lagged SSE client to guarantee gateway liveness
		}
	}
}

// RingBuffer is a fixed-capacity, O(1)-push thread-safe circular buffer for
// rolling time-series samples (CPU, Memory, QPS) with zero unbounded growth.
type RingBuffer[T any] struct {
	mu   sync.RWMutex
	buf  []T
	head int
	size int
}

func NewRingBuffer[T any](capacity int) *RingBuffer[T] {
	if capacity <= 0 {
		capacity = 60
	}
	return &RingBuffer[T]{buf: make([]T, capacity)}
}

func (r *RingBuffer[T]) Push(v T) {
	r.mu.Lock()
	defer r.mu.Unlock()
	capN := len(r.buf)
	if r.size < capN {
		r.buf[(r.head+r.size)%capN] = v
		r.size++
		return
	}
	r.buf[r.head] = v
	r.head = (r.head + 1) % capN
}

func (r *RingBuffer[T]) Snapshot() []T {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]T, r.size)
	capN := len(r.buf)
	for i := 0; i < r.size; i++ {
		out[i] = r.buf[(r.head+i)%capN]
	}
	return out
}
