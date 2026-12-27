package sandbox

import "testing"

func TestContainerNetworkDenyWins(t *testing.T) {
	allow, deny := true, false
	tests := []struct {
		name       string
		requested  bool
		configured *bool
		want       bool
	}{
		{name: "policy deny cannot be overridden", requested: false, configured: &allow, want: false},
		{name: "sandbox deny cannot be overridden", requested: true, configured: &deny, want: false},
		{name: "both allow", requested: true, configured: &allow, want: true},
		{name: "unspecified sandbox follows policy", requested: true, want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := containerNetworkEnabled(tc.requested, tc.configured); got != tc.want {
				t.Fatalf("network enabled = %v, want %v", got, tc.want)
			}
		})
	}
}
