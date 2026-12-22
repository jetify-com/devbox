// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package devpkg

import (
	"slices"
	"strings"
	"testing"

	"go.jetify.com/devbox/internal/devbox/devopt"
	"go.jetify.com/devbox/internal/lock"
	"go.jetify.com/devbox/internal/nix"
)

// outOnlyLockfile locks only the "out" output, like a legacy store_path entry.
type outOnlyLockfile struct{ lockfile }

func (l *outOnlyLockfile) Resolve(pkg string) (*lock.Package, error) {
	entry, err := l.lockfile.Resolve(pkg)
	if err != nil {
		return nil, err
	}
	entry.Systems = map[string]*lock.SystemInfo{nix.System(): {Outputs: []lock.Output{{
		Name:    "out",
		Default: true,
		Path:    "/nix/store/00000000000000000000000000000000-hello-1.0",
	}}}}
	return entry, nil
}

func TestSelectedOutputMissingFromLockfile(t *testing.T) {
	for _, outputs := range [][]string{{"dev"}, {"out", "dev"}} {
		t.Run(strings.Join(outputs, ","), func(t *testing.T) {
			pkg := PackageFromStringWithOptions(
				"hello@1.0", &outOnlyLockfile{}, devopt.AddOpts{Outputs: outputs},
			)

			inCache, err := pkg.IsInBinaryCache()
			if err != nil || inCache {
				t.Errorf("IsInBinaryCache() = %v, %v; want false, nil", inCache, err)
			}
			// Partial store paths would make a package with a missing output
			// look installed.
			paths, err := pkg.GetResolvedStorePaths()
			if err != nil || len(paths) != 0 {
				t.Errorf("GetResolvedStorePaths() = %v, %v; want none", paths, err)
			}
			withCache, err := pkg.GetOutputsWithCache()
			if err != nil || slices.ContainsFunc(withCache, func(o Output) bool { return o.CacheURI != "" }) {
				t.Errorf("GetOutputsWithCache() = %v, %v; want no cache URIs", withCache, err)
			}
			installables, err := pkg.Installables()
			if err != nil {
				t.Fatalf("Installables() error: %v", err)
			}
			for _, installable := range installables {
				if !strings.HasSuffix(installable, "^"+strings.Join(slices.Sorted(slices.Values(outputs)), ",")) {
					t.Errorf("installable %q doesn't select outputs %v", installable, outputs)
				}
			}
		})
	}
}
