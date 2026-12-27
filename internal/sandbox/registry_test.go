package sandbox

import (
	"strings"
	"testing"
)

func TestRegistryRequiresExplicitSandboxName(t *testing.T) {
	registry := NewRegistry()
	registry.Register("trusted-local", &Fake{BoxName: "trusted-local"})
	if _, err := registry.Get(""); err == nil || !strings.Contains(err.Error(), "sandbox name is required") {
		t.Fatalf("error = %v", err)
	}
	if _, err := registry.Get("trusted-local"); err != nil {
		t.Fatal(err)
	}
}
