package devpkg

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"go.jetify.com/devbox/internal/debug"
	"go.jetify.com/devbox/internal/lock"
	"go.jetify.com/devbox/internal/nix"
	"go.jetify.com/devbox/internal/xdg"
	"go.jetify.com/pkg/filecache"
	"golang.org/x/sync/errgroup"
)

// binaryCache is the store that is checked for this package's binaries. A
// package whose outputs are found there is installed by its store path instead
// of being evaluated from nixpkgs.
const binaryCache = "https://cache.nixos.org"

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

// IsInBinaryCache returns true if the package is in the binary cache.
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

// FillNarInfoCache checks the remote binary cache for the narinfo of each
// package in the list, and caches the result.
// Callers of IsInBinaryCache may call this function first as a perf-optimization.
func FillNarInfoCache(ctx context.Context, packages ...*Package) error {
	defer debug.FunctionTimer().End()

	eligiblePackages := eligibleForBinaryCache(packages)
	if len(eligiblePackages) == 0 {
		return nil
	}

	var fetches []func() error
	for _, p := range eligiblePackages {
		pkg := p // copy the loop variable since its used in a closure below
		outputNames, err := pkg.GetOutputNames()
		if err != nil {
			return err
		}

		for _, outputName := range outputNames {
			name := outputName
			fetches = append(fetches, func() error {
				_, err := pkg.fetchNarInfoStatusOnce(name)
				return err
			})
		}
	}
	return runNarInfoFetches(ctx, fetches)
}

// maxConcurrentNarInfoFetches bounds how many narinfo requests
// FillNarInfoCache makes at once.
const maxConcurrentNarInfoFetches = 16

// runNarInfoFetches runs the fetches with at most maxConcurrentNarInfoFetches
// in flight. One request per output to a single host invites rate limiting.
func runNarInfoFetches(ctx context.Context, fetches []func() error) error {
	group, _ := errgroup.WithContext(ctx)
	group.SetLimit(maxConcurrentNarInfoFetches)
	for _, fetch := range fetches {
		group.Go(fetch)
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
		inCache, err := fetchNarInfoStatusFromHTTP(ctx, binaryCache, hash)
		if err != nil {
			return nil, err
		}
		if inCache {
			outputToCache[output.Name] = binaryCache
		}
	}

	return outputToCache, nil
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

// narInfoHTTPTimeout bounds each narinfo HEAD request. The binary cache check
// is only an optimization, so a slow cache shouldn't hold up the command.
var narInfoHTTPTimeout = 5 * time.Second

// fetchNarInfoStatusFromHTTP reports whether the narinfo for hash exists in the
// binary cache at uri. Transport failures (timeouts, DNS errors, connection
// resets) are treated as a cache miss rather than an error: the caller falls
// back to letting Nix build or substitute the package itself, so a flaky
// cache.nixos.org only makes the command slower, not fail.
//
// Results are cached in memory for the life of the process. Hits are also
// cached on disk so that later commands don't repeat the request.
func fetchNarInfoStatusFromHTTP(
	ctx context.Context,
	uri string,
	hash string,
) (bool, error) {
	// The key includes the cache URI so that a hit in one binary cache is never
	// reported for another.
	key := fmt.Sprintf("%s/%s", uri, hash)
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

// narInfoRetries is how many more times a narinfo request is made after a
// transient status (429 or 5xx), and narInfoRetryDelay is the wait before the
// first retry, doubled before each next one.
var (
	narInfoRetries    = 2
	narInfoRetryDelay = 250 * time.Millisecond
)

// headNarInfo makes a HEAD request for the narinfo of hash in the binary cache
// at uri. A 429 or 5xx says nothing about the path, so it is retried; any
// other status but 200 is a miss, as is a transient status that
// outlasts the retries.
func headNarInfo(ctx context.Context, uri, hash string) (bool, error) {
	delay := narInfoRetryDelay
	for attempt := 0; ; attempt++ {
		status, err := headNarInfoOnce(ctx, uri, hash)
		if err != nil {
			return false, err
		}
		if !isTransientStatus(status) || attempt == narInfoRetries {
			return status == http.StatusOK, nil
		}
		slog.Debug("binary cache narinfo check got a transient status, retrying", "status", status, "hash", hash)
		select {
		case <-ctx.Done():
			return false, nil
		case <-time.After(delay):
		}
		delay *= 2
	}
}

// headNarInfoOnce makes one HEAD request and returns its status, or 0 when the
// request failed in transport.
func headNarInfoOnce(ctx context.Context, uri, hash string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, narInfoHTTPTimeout)
	defer cancel()
	url := fmt.Sprintf("%s/%s.narinfo", uri, hash)
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return 0, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Debug("binary cache narinfo check failed, assuming not cached", "url", url, "err", err)
		return 0, nil
	}
	defer res.Body.Close()
	return res.StatusCode, nil
}

// isTransientStatus reports whether status may change on a retry.
func isTransientStatus(status int) bool {
	return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
}
