// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package lock

import (
	"context"
	stderrors "errors"
	"fmt"
	"log/slog"
	"net/url"
	"sync"
	"time"

	"github.com/pkg/errors"
	"github.com/samber/lo"
	"go.jetify.com/devbox/internal/boxcli/featureflag"
	"go.jetify.com/devbox/internal/boxcli/usererr"
	"go.jetify.com/devbox/internal/devpkg/pkgtype"
	"go.jetify.com/devbox/internal/nix"
	"go.jetify.com/devbox/internal/redact"
	"go.jetify.com/devbox/internal/searcher"
	"go.jetify.com/devbox/nix/flake"
	"golang.org/x/sync/errgroup"
)

// FetchResolvedPackage fetches a resolution but does not write it to the lock
// struct. This allows testing new versions of packages without writing to the
// lock. This is useful to avoid changing nixpkgs commit hashes when version has
// not changed. This can happen when doing `devbox update` and search has
// a newer hash than the lock file but same version. In that case we don't want
// to update because it would be slow and wasteful.
//
// When refresh is true, flake ref resolution bypasses nix's own cache via
// `--refresh`. This should only be set on the `devbox update` path; other
// callers (Add, install, outdated checks) prefer the cache.
func (f *File) FetchResolvedPackage(pkg string, refresh bool) (*Package, error) {
	if pkgtype.IsFlake(pkg) {
		installable, err := flake.ParseInstallable(pkg)
		if err != nil {
			return nil, fmt.Errorf("package %q: %v", pkg, err)
		}
		installable.Ref, err = lockFlake(context.TODO(), installable.Ref, refresh)
		if err != nil {
			return nil, err
		}
		locked := &Package{Resolved: installable.String()}
		if installable.Ref.LastModified != 0 {
			locked.LastModified = time.Unix(installable.Ref.LastModified, 0).UTC().Format(time.RFC3339)
		}
		return locked, nil
	}

	name, version, _ := searcher.ParseVersionedPackage(pkg)
	if version == "" {
		return nil, usererr.New("No version specified for %q.", name)
	}

	if pkgtype.IsRunX(pkg) {
		ref, err := ResolveRunXPackage(context.TODO(), pkg)
		if err != nil {
			return nil, err
		}
		return &Package{
			Resolved: ref.String(),
			Version:  ref.Version,
		}, nil
	}
	if featureflag.ResolveV2.Enabled() {
		return resolveV2(context.TODO(), name, version)
	}

	packageVersion, err := searcher.Client().Resolve(name, version)
	if errors.Is(err, searcher.ErrNotFound) {
		return nil, errors.Wrapf(nix.ErrPackageNotFound, "%s@%s", name, version)
	}
	if err != nil {
		return nil, err
	}

	sysInfos, err := buildLockSystemInfos(packageVersion)
	if err != nil {
		return nil, err
	}
	packageInfo, err := selectForSystem(packageVersion.Systems)
	if err != nil {
		return nil, fmt.Errorf("no systems found for package %q", name)
	}

	if len(packageInfo.AttrPaths) == 0 {
		return nil, fmt.Errorf("no attr paths found for package %q", name)
	}

	return &Package{
		LastModified: time.Unix(int64(packageInfo.LastUpdated), 0).UTC().
			Format(time.RFC3339),
		Resolved: fmt.Sprintf(
			"github:NixOS/nixpkgs/%s#%s",
			packageInfo.CommitHash,
			packageInfo.AttrPaths[0],
		),
		Version: packageInfo.Version,
		Source:  devboxSearchSource,
		Systems: sysInfos,
	}, nil
}

func resolveV2(ctx context.Context, name, version string) (*Package, error) {
	resolved, err := searcher.Client().ResolveV2(ctx, name, version)
	if errors.Is(err, searcher.ErrNotFound) {
		return nil, redact.Errorf("%s@%s: %w", name, version, nix.ErrPackageNotFound)
	}
	if err != nil {
		return nil, err
	}

	// /v2/resolve never returns a success with no systems.
	sysPkg, _ := selectForSystem(resolved.Systems)
	pkg := &Package{
		LastModified: sysPkg.LastUpdated.Format(time.RFC3339),
		Resolved:     sysPkg.FlakeInstallable.String(),
		Source:       devboxSearchSource,
		Version:      resolved.Version,
		Systems:      make(map[string]*SystemInfo, len(resolved.Systems)),
	}
	for sys, info := range resolved.Systems {
		if len(info.Outputs) != 0 {
			outputs := make([]Output, len(info.Outputs))
			for i, out := range info.Outputs {
				outputs[i] = Output{
					Name:    out.Name,
					Path:    out.Path,
					Default: out.Default,
				}
			}
			storePath := ""
			if len(outputs) > 0 {
				// We pick the first output as the store path. Note, this is sub-optimal because
				// it may not include all the default outputs of the nix package, but is what older
				// Devbox used to do. And this code is for backwards-compatibility.
				//
				// Unlike /v2/resolve, the /v1/resolve endpoint does not return the store path. It
				// returns the commit hash and we run `nix store path-from-hash-part` to get the store path.
				// For some packages, this would return the store path of the first default output.
				//
				// For example, curl has default outputs `bin` and `man`. Previously, we would only install
				// the `bin` output as `v1/resolve`'s commit hash would match that. With /v2/resolve, we
				// install both outputs. So, team members on older Devbox will see just `bin` installed while
				// team members on newer Devbox will see both `bin` and `man` installed.
				storePath = outputs[0].Path
			}
			pkg.Systems[sys] = &SystemInfo{
				Outputs:   outputs,
				StorePath: storePath,
			}
		}
	}
	return pkg, nil
}

func selectForSystem[V any](systems map[string]V) (v V, err error) {
	if v, ok := systems[nix.System()]; ok {
		return v, nil
	}
	if v, ok := systems["x86_64-linux"]; ok {
		return v, nil
	}
	for _, v := range systems {
		return v, nil
	}
	return v, redact.Errorf("no systems found")
}

func buildLockSystemInfos(pkg *searcher.PackageVersion) (map[string]*SystemInfo, error) {
	// guard against missing search data
	systems := lo.PickBy(pkg.Systems, func(sysName string, sysInfo searcher.PackageInfo) bool {
		return sysInfo.StoreHash != "" && sysInfo.StoreName != ""
	})

	group, ctx := errgroup.WithContext(context.Background())

	var storePathLock sync.RWMutex
	sysStorePaths := map[string]string{}
	for _sysName, _sysInfo := range systems {
		sysName := _sysName // capture range variable
		sysInfo := _sysInfo // capture range variable

		group.Go(func() error {
			path, err := storePathFromBinaryCaches(ctx, sysInfo.StoreHash)
			if err != nil {
				// Should we report this to sentry to collect data?
				slog.Error("failed to resolve store path", "system", sysName, "store_hash", sysInfo.StoreHash, "err", err)
				// Instead of erroring, we can just skip this package. It can install via the slow path.
				return nil
			}
			storePathLock.Lock()
			sysStorePaths[sysName] = path
			storePathLock.Unlock()
			return nil
		})
	}
	err := group.Wait()
	if err != nil {
		return nil, err
	}

	sysInfos := map[string]*SystemInfo{}
	for sysName, storePath := range sysStorePaths {
		sysInfo := &SystemInfo{
			StorePath: storePath,
		}
		sysInfo.addOutputFromLegacyStorePath()
		sysInfos[sysName] = sysInfo
	}
	return sysInfos, nil
}

// storePathFromBinaryCaches returns the full store path for hash from the first
// binary cache that has it. Caches with credentials in their URL are skipped
// because the URL is passed as a command argument, which would expose the
// credentials in logs, error messages and the process list.
func storePathFromBinaryCaches(ctx context.Context, hash string) (string, error) {
	var errs []error
	for _, cache := range cachesWithoutCredentials(nix.BinaryCaches()) {
		path, err := nix.StorePathFromHashPart(ctx, hash, cache)
		if err == nil {
			return path, nil
		}
		errs = append(errs, err)
	}
	if len(errs) == 0 {
		return "", stderrors.New("no binary caches to query")
	}
	return "", stderrors.Join(errs...)
}

func cachesWithoutCredentials(caches []string) []string {
	return lo.Filter(caches, func(cache string, _ int) bool {
		u, err := url.Parse(cache)
		return err == nil && u.User == nil
	})
}

func lockFlake(ctx context.Context, ref flake.Ref, refresh bool) (flake.Ref, error) {
	if ref.Locked() {
		return ref, nil
	}

	// Nix requires a NAR hash for GitHub flakes to be locked. A Devbox lock
	// file is a bit more lenient and only requires a revision so that we
	// don't need to download the nixpkgs source for cached packages. If the
	// search index is ever able to return the NAR hash then we can remove
	// this check. A pinned rev can't change, so this also applies when
	// refresh is requested.
	if ref.Type == flake.TypeGitHub && ref.Rev != "" {
		return ref, nil
	}

	var meta nix.FlakeMetadata
	var err error
	// For nixpkgs, we cache resolutions (currently flakeCacheTTL=30 days) to avoid downloading
	// new nixpkgs too often which is really slow and rarely changes anything.
	//
	// Ideally we can do something similar for all packages (flake and otherwise)
	// Specifically, if user adds python@3.12 (or python@latest that resolves to 3.12) and that
	// package is already installed, we should use it instead of using 3.12 from search service
	// (which may have different store path). This would allow all devbox projects to share packages
	// if the version resolution is the same.
	//
	// That said, the logic for caching resolved versions and non-locked flake references would not
	// be the same.
	if ref.IsNixpkgs() && !refresh {
		meta, err = nix.ResolveCachedFlake(ctx, ref)
	} else {
		meta, err = nix.ResolveFlake(ctx, ref, refresh)
	}

	if err != nil {
		return ref, err
	}
	return meta.Locked, nil
}
