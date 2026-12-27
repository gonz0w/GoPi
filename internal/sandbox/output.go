package sandbox

const defaultMaxOutputBytes = 1 << 20

type boundedWriter struct {
	buf       []byte
	max       int
	truncated bool
}

func newBoundedWriter(max int) *boundedWriter {
	if max <= 0 {
		max = defaultMaxOutputBytes
	}
	return &boundedWriter{max: max}
}

func (w *boundedWriter) Write(p []byte) (int, error) {
	n := len(p)
	if len(w.buf)+n <= w.max {
		w.buf = append(w.buf, p...)
		return n, nil
	}

	w.truncated = true
	if n >= w.max {
		w.buf = append(w.buf[:0], p[n-w.max:]...)
		return n, nil
	}

	drop := len(w.buf) + n - w.max
	copy(w.buf, w.buf[drop:])
	w.buf = append(w.buf[:len(w.buf)-drop], p...)
	return n, nil
}

func (w *boundedWriter) String() string {
	return string(w.buf)
}

func (w *boundedWriter) Truncated() bool {
	return w.truncated
}
