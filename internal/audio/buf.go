package audio

import "sync"

// AudioBuf is a thread-safe byte buffer for decoupling the audio producer
// from the RTP sender (20 ms ticker).
type AudioBuf struct {
	mu  sync.Mutex
	buf []byte
}

// Write appends data to the buffer.
func (b *AudioBuf) Write(data []byte) {
	if len(data) == 0 {
		return
	}
	b.mu.Lock()
	b.buf = append(b.buf, data...)
	b.mu.Unlock()
}

// Read returns exactly n bytes, padding the tail with PCMU silence if necessary.
func (b *AudioBuf) Read(n int) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()

	out := make([]byte, n)
	take := n
	if take > len(b.buf) {
		take = len(b.buf)
	}
	copy(out, b.buf[:take])
	b.buf = b.buf[take:]

	for i := take; i < n; i++ {
		out[i] = 0xFF
	}
	return out
}

// Clear discards all buffered audio (barge-in: caller pressed a digit mid-prompt).
func (b *AudioBuf) Clear() {
	b.mu.Lock()
	b.buf = b.buf[:0]
	b.mu.Unlock()
}

// Len returns the number of buffered bytes.
func (b *AudioBuf) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.buf)
}
