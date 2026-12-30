package nix

import (
	"context"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// DefaultBinaryCache is the public Nix binary cache. It's used when no HTTP(S)
// substituters can be read from the Nix configuration.
const DefaultBinaryCache = "https://cache.nixos.org"

// BinaryCaches returns the URLs of the HTTP(S) binary caches that Nix is
// configured to substitute from, in the order they're configured. The URLs have
// no trailing slash or query. It always returns at least one URL.
//
// The Nix configuration is only read once per process.
var BinaryCaches = sync.OnceValue(func() []string {
	cfg, err := CurrentConfig(context.Background())
	if err != nil {
		slog.Debug("failed to read substituters from nix config, using default binary cache", "err", err)
	}
	return cfg.binaryCaches()
})

func (c Config) binaryCaches() []string {
	var caches []string
	for _, substituter := range c.Substituters.Value {
		u, err := url.Parse(substituter)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			// Devbox can only query HTTP caches. Nix still substitutes from
			// the other kinds (s3://, file://, ssh://...) on its own.
			continue
		}

		// The query holds Nix store settings, such as ?priority=10. Trailing
		// slashes must go because some caches, including cache.nixos.org,
		// respond to //<hash>.narinfo with a 404.
		cache, _, _ := strings.Cut(substituter, "?")
		cache = strings.TrimRight(cache, "/")
		if !slices.Contains(caches, cache) {
			caches = append(caches, cache)
		}
	}
	if len(caches) == 0 {
		return []string{DefaultBinaryCache}
	}
	return caches
}
