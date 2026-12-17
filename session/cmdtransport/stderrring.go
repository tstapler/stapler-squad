package cmdtransport

import "sync"

// StderrLimit is the number of trailing stderr bytes kept per process.
const StderrLimit = 8192

// StderrRing is an io.Writer that keeps only the last N bytes written. Write
// never blocks and never fails, so a chatty child cannot stall on stderr.
type StderrRing struct {
	mu    sync.Mutex
	buf   []byte
	start int
	n     int
}

// NewStderrRing returns a ring that keeps the last limit bytes.
func NewStderrRing(limit int) *StderrRing {
	return &StderrRing{buf: make([]byte, limit)}
}

// Write implements io.Writer.
func (r *StderrRing) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	total := len(p)
	if len(r.buf) == 0 {
		return total, nil
	}
	if len(p) >= len(r.buf) {
		p = p[len(p)-len(r.buf):]
		copy(r.buf, p)
		r.start, r.n = 0, len(r.buf)
		return total, nil
	}
	for _, b := range p {
		end := (r.start + r.n) % len(r.buf)
		r.buf[end] = b
		if r.n < len(r.buf) {
			r.n++
		} else {
			r.start = (r.start + 1) % len(r.buf)
		}
	}
	return total, nil
}

// Bytes returns a copy of the retained tail, oldest byte first.
func (r *StderrRing) Bytes() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]byte, r.n)
	for i := 0; i < r.n; i++ {
		out[i] = r.buf[(r.start+i)%len(r.buf)]
	}
	return out
}
