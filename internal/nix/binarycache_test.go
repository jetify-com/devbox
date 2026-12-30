package nix

import (
	"slices"
	"testing"
)

func TestConfigBinaryCaches(t *testing.T) {
	tests := []struct {
		name         string
		substituters []string
		want         []string
	}{
		{"none", nil, []string{DefaultBinaryCache}},
		{"nix default", []string{"https://cache.nixos.org/"}, []string{DefaultBinaryCache}},
		{
			"keeps order",
			[]string{"https://team.example.com", "https://cache.nixos.org/"},
			[]string{"https://team.example.com", DefaultBinaryCache},
		},
		{
			"strips query and trailing slashes",
			[]string{"https://a.example.com/nix/?priority=10", "http://b.example.com//", "https://c.example.com?trusted=1"},
			[]string{"https://a.example.com/nix", "http://b.example.com", "https://c.example.com"},
		},
		{
			"skips caches that aren't http",
			[]string{"s3://bucket?region=us-east-1", "file:///tmp/cache", "daemon", "https://a.example.com"},
			[]string{"https://a.example.com"},
		},
		{"only non-http", []string{"file:///tmp/cache"}, []string{DefaultBinaryCache}},
		{
			"removes duplicates",
			[]string{"https://cache.nixos.org", "https://cache.nixos.org/"},
			[]string{DefaultBinaryCache},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{Substituters: ConfigField[[]string]{Value: tt.substituters}}
			if got := cfg.binaryCaches(); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCurrentConfigBinaryCaches(t *testing.T) {
	t.Setenv("NIX_CONFIG", "substituters = https://team.example.com/?priority=10 https://cache.nixos.org/")

	cfg, err := CurrentConfig(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// Contains instead of Equal because the machine's nix.conf may have
	// extra-substituters.
	got := cfg.binaryCaches()
	for _, want := range []string{"https://team.example.com", DefaultBinaryCache} {
		if !slices.Contains(got, want) {
			t.Errorf("got %q, want it to contain %q", got, want)
		}
	}
}
