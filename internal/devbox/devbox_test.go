// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package devbox

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.jetify.com/devbox/internal/devbox/envpath"

	"go.jetify.com/devbox/internal/devbox/devopt"
	"go.jetify.com/devbox/internal/devconfig"
	"go.jetify.com/devbox/internal/envir"
	"go.jetify.com/devbox/internal/nix"
)

func TestDevbox(t *testing.T) {
	t.Setenv("TMPDIR", "/tmp")
	testPaths, err := doublestar.FilepathGlob("../../examples/**/devbox.json")
	require.NoError(t, err, "Reading testdata/ should not fail")

	assert.Greater(t, len(testPaths), 0, "testdata/ and examples/ should contain at least 1 test")

	for _, testPath := range testPaths {
		if !strings.Contains(testPath, "/commands/") {
			testShellPlan(t, testPath)
		}
	}
}

func testShellPlan(t *testing.T, testPath string) {
	baseDir := filepath.Dir(testPath)
	testName := fmt.Sprintf("%s_shell_plan", filepath.Base(baseDir))
	t.Run(testName, func(t *testing.T) {
		t.Setenv(envir.XDGDataHome, "/tmp/devbox")
		assert := assert.New(t)

		_, err := Open(&devopt.Opts{
			Dir:    baseDir,
			Stderr: os.Stderr,
		})
		assert.NoErrorf(err, "%s should be a valid devbox project", baseDir)
	})
}

type testNix struct {
	path string
}

func (n *testNix) PrintDevEnv(ctx context.Context, args *nix.PrintDevEnvArgs) (*nix.PrintDevEnvOut, error) {
	return &nix.PrintDevEnvOut{
		Variables: map[string]nix.Variable{
			"PATH": {
				Type:  "exported",
				Value: n.path,
			},
		},
	}, nil
}

func TestComputeEnv(t *testing.T) {
	d := devboxForTesting(t)
	d.nix = &testNix{}
	ctx := t.Context()
	env, err := d.computeEnv(ctx, false /*use cache*/, devopt.EnvOptions{})
	require.NoError(t, err, "computeEnv should not fail")
	assert.NotNil(t, env, "computeEnv should return a valid env")
}

func TestComputeDevboxPathIsIdempotent(t *testing.T) {
	devbox := devboxForTesting(t)
	devbox.nix = &testNix{"/tmp/my/path"}
	ctx := t.Context()
	env, err := devbox.computeEnv(ctx, false /*use cache*/, devopt.EnvOptions{})
	require.NoError(t, err, "computeEnv should not fail")
	path := env["PATH"]
	assert.NotEmpty(t, path, "path should not be nil")

	t.Setenv("PATH", path)
	t.Setenv(envpath.InitPathEnv, env[envpath.InitPathEnv])
	t.Setenv(envpath.PathStackEnv, env[envpath.PathStackEnv])
	t.Setenv(envpath.Key(devbox.ProjectDirHash()), env[envpath.Key(devbox.ProjectDirHash())])

	env, err = devbox.computeEnv(ctx, false /*use cache*/, devopt.EnvOptions{})
	require.NoError(t, err, "computeEnv should not fail")
	path2 := env["PATH"]

	assert.Equal(t, path, path2, "path should be the same")
}

func TestComputeDevboxPathWhenRemoving(t *testing.T) {
	devbox := devboxForTesting(t)
	devbox.nix = &testNix{"/tmp/my/path"}
	ctx := t.Context()
	env, err := devbox.computeEnv(ctx, false /*use cache*/, devopt.EnvOptions{})
	require.NoError(t, err, "computeEnv should not fail")
	path := env["PATH"]
	assert.NotEmpty(t, path, "path should not be nil")
	assert.Contains(t, path, "/tmp/my/path", "path should contain /tmp/my/path")

	t.Setenv("PATH", path)
	t.Setenv(envpath.InitPathEnv, env[envpath.InitPathEnv])
	t.Setenv(envpath.PathStackEnv, env[envpath.PathStackEnv])
	t.Setenv(envpath.Key(devbox.ProjectDirHash()), env[envpath.Key(devbox.ProjectDirHash())])

	devbox.nix.(*testNix).path = ""
	env, err = devbox.computeEnv(ctx, false /*use cache*/, devopt.EnvOptions{})
	require.NoError(t, err, "computeEnv should not fail")
	path2 := env["PATH"]
	assert.NotContains(t, path2, "/tmp/my/path", "path should not contain /tmp/my/path")

	assert.NotEqual(t, path, path2, "path should not be the same")
}

// testNixVars is a nix.Nixer mock whose PrintDevEnv returns the given vars.
type testNixVars struct {
	vars map[string]string
}

func (n *testNixVars) PrintDevEnv(ctx context.Context, args *nix.PrintDevEnvArgs) (*nix.PrintDevEnvOut, error) {
	variables := map[string]nix.Variable{}
	for k, v := range n.vars {
		variables[k] = nix.Variable{Type: "exported", Value: v}
	}
	return &nix.PrintDevEnvOut{Variables: variables}, nil
}

func TestPreservePassthroughEnvVars(t *testing.T) {
	const userBundle = "/Library/Application Support/Netskope/STAgent/data/nscacert_combined.pem"
	const nixBundle = "/nix/store/abc-nss-cacert-3.108/etc/ssl/certs/ca-bundle.crt"

	t.Run("restores user value when set", func(t *testing.T) {
		env := map[string]string{"NIX_SSL_CERT_FILE": nixBundle, "SSL_CERT_FILE": nixBundle}
		userEnv := map[string]string{"NIX_SSL_CERT_FILE": userBundle, "SSL_CERT_FILE": userBundle}
		preservePassthroughEnvVars(env, userEnv)
		assert.Equal(t, userBundle, env["NIX_SSL_CERT_FILE"])
		assert.Equal(t, userBundle, env["SSL_CERT_FILE"])
	})

	t.Run("keeps nix value when user did not set one", func(t *testing.T) {
		env := map[string]string{"NIX_SSL_CERT_FILE": nixBundle}
		preservePassthroughEnvVars(env, map[string]string{})
		assert.Equal(t, nixBundle, env["NIX_SSL_CERT_FILE"])
	})

	t.Run("ignores empty user value", func(t *testing.T) {
		env := map[string]string{"NIX_SSL_CERT_FILE": nixBundle}
		preservePassthroughEnvVars(env, map[string]string{"NIX_SSL_CERT_FILE": ""})
		assert.Equal(t, nixBundle, env["NIX_SSL_CERT_FILE"])
	})
}

// Regression test for #2604.
func TestComputeEnvPreservesPassthroughEnvVars(t *testing.T) {
	const userBundle = "/Library/Application Support/Netskope/STAgent/data/nscacert_combined.pem"
	const nixBundle = "/nix/store/abc-nss-cacert-3.108/etc/ssl/certs/ca-bundle.crt"

	d := devboxForTesting(t)
	d.nix = &testNixVars{vars: map[string]string{
		"PATH":              "/tmp/my/path",
		"NIX_SSL_CERT_FILE": nixBundle,
	}}

	t.Setenv("NIX_SSL_CERT_FILE", userBundle)

	env, err := d.computeEnv(t.Context(), false /*use cache*/, devopt.EnvOptions{})
	require.NoError(t, err, "computeEnv should not fail")
	assert.Equal(t, userBundle, env["NIX_SSL_CERT_FILE"],
		"the user's NIX_SSL_CERT_FILE should win over the nix dev-env value")
}

// Regression test for #3161. nixpkgs stdenv exports CONFIG_SHELL as its own
// bash in the Nix store. That path is not a Devbox GC root, so after garbage
// collection a cached print-dev-env still points at a missing binary, and
// autoconf configure scripts (node-gyp) exec it.
func TestComputeEnvIgnoresNixConfigShell(t *testing.T) {
	const nixBash = "/nix/store/azk9ni0ks4gbvy7msvaz7j7h32zllpja-bash-5.3p9/bin/bash"

	box := devboxForTesting(t)
	box.nix = &testNixVars{vars: map[string]string{
		"PATH":         "/tmp/my/path",
		"CONFIG_SHELL": nixBash,
		"HELLO":        "from-nix",
	}}

	t.Run("does not copy the nix store bash", func(t *testing.T) {
		t.Setenv("CONFIG_SHELL", "")
		require.NoError(t, os.Unsetenv("CONFIG_SHELL"))

		env, err := box.computeEnv(t.Context(), false /*use cache*/, devopt.EnvOptions{})
		require.NoError(t, err, "computeEnv should not fail")
		_, ok := env["CONFIG_SHELL"]
		assert.False(t, ok, "CONFIG_SHELL from print-dev-env should be ignored, got %q", env["CONFIG_SHELL"])
		assert.Equal(t, "from-nix", env["HELLO"])
	})

	t.Run("keeps a CONFIG_SHELL already set by the user", func(t *testing.T) {
		const userShell = "/usr/bin/bash"
		t.Setenv("CONFIG_SHELL", userShell)

		env, err := box.computeEnv(t.Context(), false /*use cache*/, devopt.EnvOptions{})
		require.NoError(t, err, "computeEnv should not fail")
		assert.Equal(t, userShell, env["CONFIG_SHELL"])
	})
}

func devboxForTesting(t *testing.T) *Devbox {
	path := t.TempDir()
	_, err := devconfig.Init(path)
	require.NoError(t, err, "InitConfig should not fail")
	d, err := Open(&devopt.Opts{
		Dir:    path,
		Stderr: os.Stderr,
	})
	require.NoError(t, err, "Open should not fail")

	return d
}

func TestSyncSymlinks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "runx", "bin")
	require.NoError(t, os.MkdirAll(dir, 0o755))

	targets := t.TempDir()
	target := func(name string) string { return filepath.Join(targets, name) }

	// Pre-existing state: one correct link, one stale link pointing at the
	// wrong target, one link that's no longer wanted, and a regular file.
	require.NoError(t, os.Symlink(target("correct"), filepath.Join(dir, "correct")))
	require.NoError(t, os.Symlink(target("old"), filepath.Join(dir, "stale")))
	require.NoError(t, os.Symlink(target("removed"), filepath.Join(dir, "removed")))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "file"), nil, 0o644))

	links := map[string]string{
		"correct": target("correct"),
		"stale":   target("stale"),
		"new":     target("new"),
		"file":    target("file"),
	}
	require.NoError(t, syncSymlinks(dir, links))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	got := map[string]string{}
	for _, e := range entries {
		dst, err := os.Readlink(filepath.Join(dir, e.Name()))
		require.NoError(t, err, "%s should be a symlink", e.Name())
		got[e.Name()] = dst
	}
	assert.Equal(t, links, got)
}

func TestSyncSymlinksConcurrent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "runx", "bin")
	targets := t.TempDir()
	links := map[string]string{}
	for i := range 50 {
		name := fmt.Sprintf("bin%d", i)
		links[name] = filepath.Join(targets, name)
	}

	errs := make(chan error, 8)
	for range cap(errs) {
		go func() { errs <- syncSymlinks(dir, links) }()
	}
	for range cap(errs) {
		assert.NoError(t, <-errs)
	}

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, len(links))
}

func TestRunXPathsWithoutRunXPackages(t *testing.T) {
	dir := t.TempDir()
	box := openStateTestProject(t, dir, stateTestConfig)
	binDir := filepath.Join(dir, ".devbox", "virtenv", "runx", "bin")

	got, err := box.RunXPaths(t.Context())
	require.NoError(t, err)
	assert.Equal(t, binDir, got)
	assert.NoDirExists(t, binDir, "runx bin dir should not be created without runx packages")

	// Links left behind by a removed runx package are cleaned up.
	require.NoError(t, os.MkdirAll(binDir, 0o755))
	require.NoError(t, os.Symlink("/nonexistent", filepath.Join(binDir, "stale")))
	_, err = box.RunXPaths(t.Context())
	require.NoError(t, err)
	entries, err := os.ReadDir(binDir)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestOpenDefaultsStderr(t *testing.T) {
	path := t.TempDir()
	_, err := devconfig.Init(path)
	require.NoError(t, err)

	d, err := Open(&devopt.Opts{Dir: path})
	require.NoError(t, err)
	assert.Equal(t, os.Stderr, d.stderr)

	// Writes to stderr, such as warnings, must not panic.
	assert.NotPanics(t, func() {
		_ = d.removeFromConfig("not-in-config")
	})
}
