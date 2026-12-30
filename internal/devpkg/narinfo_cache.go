package devpkg

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"go.jetify.com/devbox/internal/debug"
	"go.jetify.com/devbox/internal/lock"
	"go.jetify.com/devbox/internal/nix"
	"go.jetify.com/devbox/internal/xdg"
	"go.jetify.com/pkg/filecache"
	"golang.org/x/sync/errgroup"
)

// useDefaultOutputs is a special value for the outputName parameter of
// fetchNarInfoStatusOnce, which indicates that the default outputs should be
// used.
const useDefaultOutputs = "__default_outputs__"

func (p *Package) IsOutputInBinaryCache(outputName string) (bool, error) {
	if eligible, err := p.isEligibleForBinaryCache(); err != nil {
		return false, err
	} else if !eligible {
		return false, nil
	}

	return p.areExpectedOutputsInCacheOnce(outputName)
}

// IsInBinaryCache returns true if the package is in one of the binary caches that
// Nix is configured to substitute from. Such a package is installed by its store
// path instead of being evaluated from its flake.
// ALERT: Callers in a perf-sensitive code path should call FillNarInfoCache
// before calling this function.
func (p *Package) IsInBinaryCache() (bool, error) {
	if eligible, err := p.isEligibleForBinaryCache(); err != nil {
		return false, err
	} else if !eligible {
		return false, nil
	}

	return p.areExpectedOutputsInCacheOnce(useDefaultOutputs)
}

// FillNarInfoCache checks the remote binary caches for the narinfo of each
// package in the list, and caches the result.
// Callers of IsInBinaryCache may call this function first as a perf-optimization.
func FillNarInfoCache(ctx context.Context, packages ...*Package) error {
	defer debug.FunctionTimer().End()

	eligiblePackages := eligibleForBinaryCache(packages)
	if len(eligiblePackages) == 0 {
		return nil
	}

	group, _ := errgroup.WithContext(ctx)
	for _, p := range eligiblePackages {
		pkg := p // copy the loop variable since its used in a closure below
		outputNames, err := pkg.GetOutputNames()
		if err != nil {
			return err
		}

		for _, outputName := range outputNames {
			name := outputName
			group.Go(func() error {
				_, err := pkg.fetchNarInfoStatusOnce(name)
				return err
			})
		}
	}
	return group.Wait()
}

// maxConcurrentResolves bounds how many packages are resolved at once. Each
// resolve can make a search API request or run `nix flake prefetch`.
const maxConcurrentResolves = 8

// eligibleForBinaryCache returns the packages that are eligible for the binary
// cache, preserving their order. Checking eligibility resolves packages that
// aren't in the lockfile yet, so the checks run concurrently.
func eligibleForBinaryCache(packages []*Package) []*Package {
	eligible := make([]bool, len(packages))
	var group errgroup.Group
	group.SetLimit(maxConcurrentResolves)
	for i, p := range packages {
		group.Go(func() error {
			// If the package is not eligible or there is an error in
			// determining that, then skip it.
			isEligible, err := p.isEligibleForBinaryCache()
			eligible[i] = isEligible && err == nil
			return nil
		})
	}
	_ = group.Wait()

	var result []*Package
	for i, p := range packages {
		if eligible[i] {
			result = append(result, p)
		}
	}
	return result
}

// areExpectedOutputsInCacheOnce wraps fetchNarInfoStatusOnce and returns true
// if the expected outputs are in the cache.
func (p *Package) areExpectedOutputsInCacheOnce(outputName string) (bool, error) {
	outputToCache, err := p.fetchNarInfoStatusOnce(outputName)
	if err != nil {
		return false, err
	}
	if outputName == useDefaultOutputs {
		outputs, err := p.outputsForOutputName(outputName)
		// If we don't have default outputs, then we can't check if they are in the cache.
		if err != nil || len(outputs) == 0 {
			return false, err
		}
		return len(outputToCache) == len(outputs), nil
	}
	return len(outputToCache) == 1, nil
}

// fetchNarInfoStatusOnce fetches the cache status for the package and output.
// It returns a map of outputs to cache URIs for each cache hit. Missing
// outputs are not returned, and if no outputs are found, an nil map is returned.
//
// This function caches the result of the first call to avoid multiple calls
// even if there are multiple package structs for the same package.
//
// The outputName parameter is the name of the output to check for in the cache.
// If outputName is UseDefaultOutput, all default outputs will be checked.
func (p *Package) fetchNarInfoStatusOnce(
	outputName string,
) (map[string]string, error) {
	ctx := context.TODO()

	outputToCache := map[string]string{}
	outputs, err := p.outputsForOutputName(outputName)
	if err != nil {
		return nil, err
	}

	for _, output := range outputs {
		pathParts := nix.NewStorePathParts(output.Path)
		hash := pathParts.Hash
		cache, err := findInBinaryCaches(ctx, nix.BinaryCaches(), hash)
		if err != nil {
			return nil, err
		}
		if cache != "" {
			outputToCache[output.Name] = cache
		}
	}

	return outputToCache, nil
}

// findInBinaryCaches returns the first of the caches that has the narinfo for
// hash, or an empty string if none of them do.
func findInBinaryCaches(ctx context.Context, caches []string, hash string) (string, error) {
	// Look for a known hit in every cache before making any requests. Misses
	// aren't stored on disk, so otherwise each command would ask the first
	// cache again for packages that are known to be in the second one.
	if len(caches) > 1 {
		diskCache := narInfoDiskCache()
		for _, cache := range caches {
			if inCache, err := diskCache.Get(narInfoCacheKey(cache, hash)); err == nil && inCache {
				return cache, nil
			}
		}
	}

	for _, cache := range caches {
		inCache, err := fetchNarInfoStatusFromHTTP(ctx, cache, hash)
		if err != nil {
			return "", err
		}
		if inCache {
			return cache, nil
		}
	}
	return "", nil
}

func (p *Package) outputsForOutputName(output string) ([]lock.Output, error) {
	sysInfo, err := p.sysInfoIfExists()
	if err != nil || sysInfo == nil {
		return nil, err
	}

	var outputs []lock.Output
	if output == useDefaultOutputs {
		outputs = sysInfo.DefaultOutputs()
	} else {
		out, err := sysInfo.Output(output)
		if err != nil {
			return nil, err
		}
		outputs = []lock.Output{out}
	}
	return outputs, nil
}

// isEligibleForBinaryCache returns true if we have additional metadata about
// the package to query it from the binary cache.
func (p *Package) isEligibleForBinaryCache() (bool, error) {
	defer debug.FunctionTimer().End()
	// Patched packages are not in the binary cache.
	if p.Patch {
		return false, nil
	}
	sysInfo, err := p.sysInfoIfExists()
	if err != nil {
		return false, err
	}
	return sysInfo != nil, nil
}

// sysInfoIfExists returns the system info for the user's system. If the sysInfo
// is missing, then nil is returned
// NOTE: this is called from multiple go-routines and needs to be concurrency safe.
// nix.Version and nix.System are computed once, and lock.File.Resolve is safe to
// call concurrently.
func (p *Package) sysInfoIfExists() (*lock.SystemInfo, error) {
	if !p.isVersioned() {
		return nil, nil
	}

	// disable for nix < 2.17
	if !nix.AtLeast(nix.Version2_17) {
		return nil, nil
	}

	entry, err := p.lockfile.Resolve(p.Raw)
	if err != nil {
		return nil, err
	}

	if entry.Systems == nil {
		return nil, nil
	}

	// Check if the user's system's info is present in the lockfile
	sysInfo, ok := entry.Systems[nix.System()]
	if !ok {
		return nil, nil
	}
	return sysInfo, nil
}

// narInfoStatusFnCache is the in-memory layer of the narinfo cache. It dedupes
// lookups within a process, including concurrent ones from FillNarInfoCache,
// and holds both hits and misses.
var narInfoStatusFnCache = sync.Map{}

// narInfoDiskCacheTTL is how long a narinfo hit is trusted on disk. The narinfo
// for a store path hash is effectively immutable, so this only guards against a
// cache dropping old paths. It matches the default of Nix's own
// narinfo-cache-positive-ttl.
const narInfoDiskCacheTTL = 30 * 24 * time.Hour

// narInfoDiskCache returns the on-disk layer of the narinfo cache. It only
// stores hits. Misses stay in memory because they can become hits later (a path
// that hasn't been built and pushed yet), and because transport failures are
// reported as misses, so persisting them would make a network blip stick.
func narInfoDiskCache() *filecache.Cache[bool] {
	return filecache.New("devbox/narinfo", filecache.WithCacheDir[bool](xdg.CacheSubpath("")))
}

// narInfoCacheKey returns the key for hash in the in-memory and on-disk narinfo
// caches. It includes the binary cache's URI so that a hit in one binary cache is
// never reported for another. Any password in the URI is masked because the key
// is logged and used for file names.
func narInfoCacheKey(uri, hash string) string {
	if u, err := url.Parse(uri); err == nil && u.User != nil {
		uri = u.Redacted()
	}
	return fmt.Sprintf("%s/%s", uri, hash)
}

// narInfoHTTPTimeout bounds each narinfo HEAD request. The binary cache check
// is only an optimization, so a slow cache shouldn't hold up the command.
var narInfoHTTPTimeout = 5 * time.Second

// fetchNarInfoStatusFromHTTP reports whether the narinfo for hash exists in the
// binary cache at uri. Transport failures (timeouts, DNS errors, connection
// resets) are treated as a cache miss rather than an error: the caller falls
// back to letting Nix build or substitute the package itself, so a flaky
// cache only makes the command slower, not fail.
//
// Results are cached in memory for the life of the process. Hits are also
// cached on disk so that later commands don't repeat the request.
func fetchNarInfoStatusFromHTTP(
	ctx context.Context,
	uri string,
	hash string,
) (bool, error) {
	key := narInfoCacheKey(uri, hash)
	fetch, _ := narInfoStatusFnCache.LoadOrStore(key, sync.OnceValues(
		func() (bool, error) {
			diskCache := narInfoDiskCache()
			if inCache, err := diskCache.Get(key); err == nil && inCache {
				return true, nil
			}

			inCache, err := headNarInfo(ctx, uri, hash)
			if err == nil && inCache {
				// The disk cache is only an optimization, so failing to write
				// it shouldn't fail the command.
				if err := diskCache.Set(key, true, narInfoDiskCacheTTL); err != nil {
					slog.Debug("failed to write narinfo disk cache", "key", key, "err", err)
				}
			}
			return inCache, err
		},
	))
	return fetch.(func() (bool, error))()
}

// headNarInfo makes a HEAD request for the narinfo of hash in the binary cache
// at uri.
func headNarInfo(ctx context.Context, uri, hash string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, narInfoHTTPTimeout)
	defer cancel()
	url := fmt.Sprintf("%s/%s.narinfo", uri, hash)
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return false, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Debug("binary cache narinfo check failed, assuming not cached", "url", req.URL.Redacted(), "err", err)
		return false, nil
	}
	defer res.Body.Close()
	return res.StatusCode == http.StatusOK, nil
}
