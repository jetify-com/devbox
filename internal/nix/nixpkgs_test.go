package nix

import (
	"slices"
	"testing"
)

func TestDefaultNixpkgsBranch(t *testing.T) {
	tests := map[string]string{
		"x86_64-darwin":  "nixpkgs-26.05-darwin",
		"aarch64-darwin": "nixpkgs-unstable",
		"x86_64-linux":   "nixpkgs-unstable",
		"aarch64-linux":  "nixpkgs-unstable",
		"":               "nixpkgs-unstable", // Nix isn't installed
	}
	for system, want := range tests {
		got := DefaultNixpkgsBranch(system)
		if got != want {
			t.Errorf("DefaultNixpkgsBranch(%q) = %q, want %q", system, got, want)
		}
		if !slices.Contains(DefaultNixpkgsBranches, got) {
			t.Errorf("DefaultNixpkgsBranches doesn't contain %q", got)
		}
	}
}
