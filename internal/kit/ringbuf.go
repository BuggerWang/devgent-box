package kit

// RingBuffer is a bounded FIFO ring buffer enforcing both a maximum item count
// and an optional maximum byte budget with O(1) push and zero backing-array drift.
type RingBuffer[T any] struct {
	buf      []T
	sizes    []int
	head     int
	count    int
	maxItems int
	maxBytes int
	curBytes int
	sizeOf   func(T) int
}

// NewRingBuffer constructs a bounded ring buffer. If maxBytes > 0 and sizeOf != nil,
// oldest entries are evicted whenever adding an item would exceed maxBytes.
func NewRingBuffer[T any](maxItems, maxBytes int, sizeOf func(T) int) *RingBuffer[T] {
	if maxItems <= 0 {
		maxItems = 128
	}
	rb := &RingBuffer[T]{
		buf:      make([]T, maxItems),
		maxItems: maxItems,
		maxBytes: maxBytes,
		sizeOf:   sizeOf,
	}
	if maxBytes > 0 && sizeOf != nil {
		rb.sizes = make([]int, maxItems)
	}
	return rb
}

// Push appends item, evicting the oldest entry (or entries under byte cap) if full.
func (r *RingBuffer[T]) Push(item T) {
	itemBytes := 0
	if r.sizes != nil {
		itemBytes = r.sizeOf(item)
		if itemBytes < 0 {
			itemBytes = 0
		}
		for r.count > 0 && r.curBytes+itemBytes > r.maxBytes {
			r.evictOldest()
		}
	}
	if r.count == r.maxItems {
		r.evictOldest()
	}
	idx := (r.head + r.count) % r.maxItems
	r.buf[idx] = item
	if r.sizes != nil {
		r.sizes[idx] = itemBytes
		r.curBytes += itemBytes
	}
	r.count++
}

func (r *RingBuffer[T]) evictOldest() {
	if r.count == 0 {
		return
	}
	var zero T
	r.buf[r.head] = zero // release pointers for GC
	if r.sizes != nil {
		r.curBytes -= r.sizes[r.head]
		r.sizes[r.head] = 0
	}
	r.head = (r.head + 1) % r.maxItems
	r.count--
}

// Len returns the current number of stored items.
func (r *RingBuffer[T]) Len() int { return r.count }

// Bytes returns the tracked byte footprint when configured with a byte cap.
func (r *RingBuffer[T]) Bytes() int { return r.curBytes }

// Tail returns a chronological copy of the last n items (or all items if n <= 0 or n >= Len()).
func (r *RingBuffer[T]) Tail(n int) []T {
	if r.count == 0 {
		return []T{}
	}
	take := r.count
	if n > 0 && n < take {
		take = n
	}
	out := make([]T, take)
	start := (r.head + (r.count - take)) % r.maxItems
	first := r.maxItems - start
	if first >= take {
		copy(out, r.buf[start:start+take])
	} else {
		copy(out, r.buf[start:])
		copy(out[first:], r.buf[:take-first])
	}
	return out
}
