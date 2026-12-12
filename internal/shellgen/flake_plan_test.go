package shellgen

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.jetify.com/devbox/internal/devbox/devopt"
	"go.jetify.com/devbox/internal/devconfig/configfile"
	"go.jetify.com/devbox/internal/devpkg"
	"go.jetify.com/devbox/internal/lock"
	"go.jetify.com/devbox/nix/flake"
)

type lockMock struct{}

func (l *lockMock) Get(key string) *lock.Package {
	return nil
}

func (l *lockMock) Stdenv() flake.Ref {
	return flake.Ref{}
}

func (l *lockMock) ProjectDir() string {
	return ""
}

func (l *lockMock) Resolve(key string) (*lock.Package, error) {
	if strings.HasPrefix(key, "runx:") {
		return &lock.Package{Resolved: key}, nil
	}
	return &lock.Package{
		Resolved: "github:NixOS/nixpkgs/10b813040df67c4039086db0f6eaf65c536886c6#python312",
	}, nil
}

func TestNewGlibcPatchFlake(t *testing.T) {
	stdenv := flake.Ref{
		Type: flake.TypeGitHub,
		URL:  "https://github.com/NixOS/nixpkgs",
		Ref:  "nixpkgs-unstable",
	}

	packages := devpkg.PackagesFromStringsWithOptions([]string{"python@latest"}, &lockMock{}, devopt.AddOpts{
		Patch: string(configfile.PatchAlways),
	})

	patchFlake, err := newGlibcPatchFlake(stdenv, packages)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if patchFlake.NixpkgsGlibcFlakeRef != stdenv.String() {
		t.Errorf("expected NixpkgsGlibcFlakeRef to be %s, got %s", stdenv.String(), patchFlake.NixpkgsGlibcFlakeRef)
	}

	if len(patchFlake.Outputs.Packages) != 1 {
		t.Errorf("expected 1 package in Outputs, got %d", len(patchFlake.Outputs.Packages))
	}
}

func TestNewGlibcPatchFlakeSkipsNonNix(t *testing.T) {
	stdenv := flake.Ref{
		Type: flake.TypeGitHub,
		URL:  "https://github.com/NixOS/nixpkgs",
		Ref:  "nixpkgs-unstable",
	}
	packages := devpkg.PackagesFromStringsWithOptions(
		[]string{"python@latest", "runx:golangci/golangci-lint@latest"},
		&lockMock{},
		devopt.AddOpts{Patch: string(configfile.PatchAlways)},
	)

	patchFlake, err := newGlibcPatchFlake(stdenv, packages)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(patchFlake.Inputs) != 1 {
		t.Errorf("expected 1 flake input, got %v", patchFlake.Inputs)
	}
}

func TestStorePathExpr(t *testing.T) {
	got := storePathExpr("/nix/store/0123456789abcdfghijklmnpqrsvwxyz-python3-3.12.0")
	want := `builtins.appendContext "/nix/store/0123456789abcdfghijklmnpqrsvwxyz-python3-3.12.0" ` +
		`{ "/nix/store/0123456789abcdfghijklmnpqrsvwxyz-python3-3.12.0" = { path = true; }; }`
	if got != want {
		t.Errorf("got expression:\n%s\n\nwant:\n%s", got, want)
	}
}

// TestFlakeTemplateAvoidsFetchClosure guards against reintroducing
// builtins.fetchClosure, which Lix removed in 2.95 and which is still an
// experimental feature in Nix. Cached packages must go through storePathExpr.
func TestFlakeTemplateAvoidsFetchClosure(t *testing.T) {
	tmpl, err := tmplFS.ReadFile("tmpl/flake.nix.tmpl")
	if err != nil {
		t.Fatal("got error reading flake template:", err)
	}
	if strings.Contains(string(tmpl), "builtins.fetchClosure {") {
		t.Error("flake.nix.tmpl calls builtins.fetchClosure, which is not available in Lix >= 2.95")
	}
	if !strings.Contains(string(tmpl), "storePathExpr") {
		t.Error("flake.nix.tmpl doesn't use storePathExpr for packages in the binary cache")
	}
}

func TestCopySystemCUDALibRemovesStaleLibs(t *testing.T) {
	flakeDir := t.TempDir()
	libDir := filepath.Join(flakeDir, "lib")
	if err := os.Mkdir(libDir, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(libDir, "libcuda.so.0.0.0-stale")
	if err := os.WriteFile(stale, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}

	// The result depends on whether the system has a CUDA driver, but
	// either way the stale library should be gone.
	_ = (&glibcPatchFlake{}).copySystemCUDALib(flakeDir)
	if _, err := os.Lstat(stale); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("got stale library error %v, want %v", err, fs.ErrNotExist)
	}
}
