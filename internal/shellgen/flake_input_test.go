// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package shellgen

import (
	"testing"

	"go.jetify.com/devbox/internal/devbox/devopt"
	"go.jetify.com/devbox/internal/devpkg"
	"go.jetify.com/devbox/internal/lock"
	"go.jetify.com/devbox/internal/nix"
)

// outOnlyLocker locks only the "out" output, like a legacy store_path entry.
type outOnlyLocker struct{ lock.Locker }

func (outOnlyLocker) Resolve(string) (*lock.Package, error) {
	return &lock.Package{
		Resolved: "github:NixOS/nixpkgs/abc#hello",
		Systems: map[string]*lock.SystemInfo{
			nix.System(): {Outputs: []lock.Output{{Name: "out", Default: true}}},
		},
	}, nil
}

func TestNeedsSymlinkJoin(t *testing.T) {
	// A single output that isn't locked must still be referred to by name,
	// or the shell gets the package's default output instead.
	for output, want := range map[string]bool{"out": false, "dev": true} {
		pkg := devpkg.PackageFromStringWithOptions(
			"hello@1.0", outOnlyLocker{}, devopt.AddOpts{Outputs: []string{output}},
		)
		got, err := needsSymlinkJoin(pkg)
		if err != nil || got != want {
			t.Errorf("needsSymlinkJoin(%s) = %v, %v; want %v, nil", output, got, err, want)
		}
	}
}
