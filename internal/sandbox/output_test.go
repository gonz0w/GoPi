package sandbox

import (
	"strings"
	"testing"
)

func TestBoundedWriterUsesDefaultLimit(t *testing.T) {
	w := newBoundedWriter(0)
	input := strings.Repeat("a", defaultMaxOutputBytes+1)
	n, err := w.Write([]byte(input))
	if err != nil || n != len(input) {
		t.Fatalf("Write() = %d, %v", n, err)
	}
	if got := len(w.String()); got != defaultMaxOutputBytes {
		t.Fatalf("output length = %d, want %d", got, defaultMaxOutputBytes)
	}
	if !w.Truncated() {
		t.Fatal("output was not reported as truncated")
	}
}
