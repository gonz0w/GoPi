package checkrun

import (
	"strings"
	"testing"
)

func TestNormalizeCollapsesTimestampKeepsAssertion(t *testing.T) {
	a := "2026-08-31T16:40:27Z   FAIL: TestFoo got 1 want 2 1.2s"
	b := "FAIL: TestFoo got 1 want 2"
	ha := failingHash("unit", 1, a)
	hb := failingHash("unit", 1, b)
	if !strings.HasPrefix(ha, "sha256:") {
		t.Fatalf("hash=%q", ha)
	}
	if ha != hb {
		t.Fatalf("normalized hashes differ: %q vs %q (%q vs %q)", ha, hb, normalizeOutput(a), normalizeOutput(b))
	}
	c := "FAIL: TestBar got 1 want 2"
	hc := failingHash("unit", 1, c)
	if ha == hc {
		t.Fatalf("distinct FAIL lines hashed equal: %q", ha)
	}
}
