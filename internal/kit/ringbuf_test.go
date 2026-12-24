package kit

import "testing"

func TestRingBufferDualBounds(t *testing.T) {
	rb := NewRingBuffer[string](4, 10, func(s string) int { return len(s) })
	for _, v := range []string{"aa", "bbb", "cccc"} {
		rb.Push(v)
	}
	if rb.Len() != 3 || rb.Bytes() != 9 {
		t.Fatalf("unexpected len=%d bytes=%d", rb.Len(), rb.Bytes())
	}
	// Adding "dddd" (4 bytes) exceeds 10 bytes, so "aa" (2) and "bbb" (3) must evict -> leaves "cccc"(4)+"dddd"(4)=8
	rb.Push("dddd")
	got := rb.Tail(10)
	if len(got) != 2 || got[0] != "cccc" || got[1] != "dddd" {
		t.Fatalf("unexpected tail after byte eviction: %v", got)
	}
	// Item-count wraparound check
	rb2 := NewRingBuffer[int](3, 0, nil)
	for i := 1; i <= 5; i++ {
		rb2.Push(i)
	}
	tail := rb2.Tail(2)
	if len(tail) != 2 || tail[0] != 4 || tail[1] != 5 {
		t.Fatalf("expected [4 5], got %v", tail)
	}
}
