package devconfig

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/pkg/errors"
	"github.com/tailscale/hujson"
	"go.jetify.com/devbox/internal/conf"
	"go.jetify.com/devbox/internal/devconfig/configfile"
	"go.jetify.com/devbox/internal/lock"
	"go.jetify.com/devbox/nix/flake"
)

func TestOpen(t *testing.T) {
	t.Run("Dir", func(t *testing.T) {
		root, _, _ := mkNestedDirs(t)
		if _, err := Init(root); err != nil {
			t.Fatalf("Init(%q) error: %v", root, err)
		}

		cfg, err := Open(root)
		if err != nil {
			t.Fatalf("Open(%q) error: %v", root, err)
		}
		gotDir := filepath.Dir(cfg.Root.AbsRootPath)
		if gotDir != root {
			t.Errorf("filepath.Dir(cfg.Root.AbsRootPath) = %q, want %q", gotDir, root)
		}
	})
	t.Run("File", func(t *testing.T) {
		root, _, _ := mkNestedDirs(t)
		if _, err := Init(root); err != nil {
			t.Fatalf("Init(%q) error: %v", root, err)
		}
		path := filepath.Join(root, "devbox.json")

		cfg, err := Open(path)
		if err != nil {
			t.Fatalf("Open(%q) error: %v", path, err)
		}
		gotDir := filepath.Dir(cfg.Root.AbsRootPath)
		if gotDir != root {
			t.Errorf("filepath.Dir(cfg.Root.AbsRootPath) = %q, want %q", gotDir, root)
		}
	})
}

func TestInitSave(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	root, _, _ := mkNestedDirs(t)

	cfg, err := Init(root)
	if err != nil {
		t.Fatalf("Init(%q) error: %v", root, err)
	}
	cfg.Root.SetEnv(map[string]string{"FOO": "bar"})
	if err := cfg.Root.Save(); err != nil {
		t.Fatalf("Save() error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(cwd, configfile.DefaultName)); err == nil {
		t.Errorf("Save() wrote %s to the working directory", configfile.DefaultName)
	}
	saved, err := Open(root)
	if err != nil {
		t.Fatalf("Open(%q) error: %v", root, err)
	}
	if got := saved.Root.Env["FOO"]; got != "bar" {
		t.Errorf("saved config env FOO = %q, want %q", got, "bar")
	}

	// Saving a config that was opened from a file should overwrite that file.
	saved.Root.SetEnv(map[string]string{"FOO": "baz"})
	if err := saved.Root.Save(); err != nil {
		t.Fatalf("Save() error: %v", err)
	}
	reopened, err := Open(root)
	if err != nil {
		t.Fatalf("Open(%q) error: %v", root, err)
	}
	if got := reopened.Root.Env["FOO"]; got != "baz" {
		t.Errorf("re-saved config env FOO = %q, want %q", got, "baz")
	}
}

func TestOpenError(t *testing.T) {
	t.Run("NotExist", func(t *testing.T) {
		root, _, _ := mkNestedDirs(t)
		if _, err := Init(root); err != nil {
			t.Fatalf("Init(%q) error: %v", root, err)
		}

		path := filepath.Join(root, "notafile.json")
		cfg, err := Open(path)
		if err == nil {
			t.Fatalf("Open(%q) = %q, want error", root, cfg.Root.AbsRootPath)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			t.Error("errors.Is(err, fs.ErrNotExist) = false, want true")
		}
		if errors.Is(err, ErrNotFound) {
			t.Error("errors.Is(err, ErrNotFound) = true, want false")
		}
	})
	t.Run("NotFound", func(t *testing.T) {
		root, _, _ := mkNestedDirs(t)

		cfg, err := Open(root)
		if err == nil {
			t.Fatalf("Open(%q) = %q, want error", root, cfg.Root.AbsRootPath)
		}
		if !errors.Is(err, ErrNotFound) {
			t.Error("errors.Is(err, ErrNotFound) = false, want true")
		}
	})
	t.Run("ParentNotFound", func(t *testing.T) {
		root, child, _ := mkNestedDirs(t)
		if _, err := Init(root); err != nil {
			t.Fatalf("Init(%q) error: %v", root, err)
		}

		cfg, err := Open(child)
		if err == nil {
			t.Fatalf("Open(%q) = %q, want error", root, cfg.Root.AbsRootPath)
		}
		if !errors.Is(err, ErrNotFound) {
			t.Error("errors.Is(err, ErrNotFound) = false, want true")
		}
	})
}

// TestConfigSubdir verifies that Devbox discovers a config file stored in a
// .config subdirectory, so that projects can keep devbox.json out of their
// root directory. See jetify-com/devbox#2792.
func TestConfigSubdir(t *testing.T) {
	t.Run("Open", func(t *testing.T) {
		root, _, _ := mkNestedDirs(t)
		configDir := mkConfigSubdir(t, root)
		if _, err := Init(configDir); err != nil {
			t.Fatalf("Init(%q) error: %v", configDir, err)
		}

		cfg, err := Open(root)
		if err != nil {
			t.Fatalf("Open(%q) error: %v", root, err)
		}
		gotDir := filepath.Dir(cfg.Root.AbsRootPath)
		if gotDir != configDir {
			t.Errorf("filepath.Dir(cfg.Root.AbsRootPath) = %q, want %q", gotDir, configDir)
		}
	})
	t.Run("RootConfigTakesPrecedence", func(t *testing.T) {
		root, _, _ := mkNestedDirs(t)
		if _, err := Init(root); err != nil {
			t.Fatalf("Init(%q) error: %v", root, err)
		}
		configDir := mkConfigSubdir(t, root)
		if _, err := Init(configDir); err != nil {
			t.Fatalf("Init(%q) error: %v", configDir, err)
		}

		cfg, err := Open(root)
		if err != nil {
			t.Fatalf("Open(%q) error: %v", root, err)
		}
		gotDir := filepath.Dir(cfg.Root.AbsRootPath)
		if gotDir != root {
			t.Errorf("filepath.Dir(cfg.Root.AbsRootPath) = %q, want %q", gotDir, root)
		}
	})
	t.Run("FindFromChildDir", func(t *testing.T) {
		root, child, _ := mkNestedDirs(t)
		configDir := mkConfigSubdir(t, root)
		if _, err := Init(configDir); err != nil {
			t.Fatalf("Init(%q) error: %v", configDir, err)
		}

		cfg, err := Find(child)
		if err != nil {
			t.Fatalf("Find(%q) error: %v", child, err)
		}
		gotDir := filepath.Dir(cfg.Root.AbsRootPath)
		if gotDir != configDir {
			t.Errorf("filepath.Dir(cfg.Root.AbsRootPath) = %q, want %q", gotDir, configDir)
		}
	})
	t.Run("NonDirConfigDoesNotBreakParentSearch", func(t *testing.T) {
		// A regular file (not a directory) named .config in an intermediate
		// directory must not stop Find's upward search for a valid parent
		// config. Reading <dir>/.config/devbox.json yields ENOTDIR here, which
		// must be treated like a missing file rather than a hard error.
		root, child, nested := mkNestedDirs(t)
		if _, err := Init(root); err != nil {
			t.Fatalf("Init(%q) error: %v", root, err)
		}
		dotConfig := filepath.Join(child, configfile.ConfigSubdir)
		if err := os.WriteFile(dotConfig, []byte("not a directory"), 0o644); err != nil {
			t.Fatalf("os.WriteFile(%q) error: %v", dotConfig, err)
		}

		cfg, err := Find(nested)
		if err != nil {
			t.Fatalf("Find(%q) error: %v", nested, err)
		}
		gotDir := filepath.Dir(cfg.Root.AbsRootPath)
		if gotDir != root {
			t.Errorf("filepath.Dir(cfg.Root.AbsRootPath) = %q, want %q", gotDir, root)
		}
	})
}

func TestFind(t *testing.T) {
	t.Run("StartInSameDir", func(t *testing.T) {
		root, child, _ := mkNestedDirs(t)
		if _, err := Init(root); err != nil {
			t.Fatalf("Init(%q) error: %v", root, err)
		}
		if _, err := Init(child); err != nil {
			t.Fatalf("Init(%q) error: %v", child, err)
		}

		cfg, err := Find(child)
		if err != nil {
			t.Fatalf("Find(%q) error: %v", child, err)
		}
		gotDir := filepath.Dir(cfg.Root.AbsRootPath)
		if gotDir != child {
			t.Errorf("filepath.Dir(cfg.Root.AbsRootPath) = %q, want %q", gotDir, child)
		}
	})
	t.Run("StartInChildDir", func(t *testing.T) {
		root, child, _ := mkNestedDirs(t)
		if _, err := Init(root); err != nil {
			t.Fatalf("Init(%q) error: %v", root, err)
		}

		cfg, err := Find(child)
		if err != nil {
			t.Fatalf("Find(%q) error: %v", child, err)
		}
		gotDir := filepath.Dir(cfg.Root.AbsRootPath)
		if gotDir != root {
			t.Errorf("filepath.Dir(cfg.Root.AbsRootPath) = %q, want %q", gotDir, root)
		}
	})
	t.Run("StartInNestedChildDir", func(t *testing.T) {
		root, child, nested := mkNestedDirs(t)
		if _, err := Init(root); err != nil {
			t.Fatalf("Init(%q) error: %v", root, err)
		}
		if _, err := Init(child); err != nil {
			t.Fatalf("Init(%q) error: %v", child, err)
		}

		cfg, err := Find(nested)
		if err != nil {
			t.Fatalf("Find(%q) error: %v", nested, err)
		}
		gotDir := filepath.Dir(cfg.Root.AbsRootPath)
		if gotDir != child {
			t.Errorf("filepath.Dir(cfg.Root.AbsRootPath) = %q, want %q", gotDir, child)
		}
	})
	t.Run("IgnoreDirsWithMatchingName", func(t *testing.T) {
		root, child, _ := mkNestedDirs(t)
		if _, err := Init(root); err != nil {
			t.Fatalf("Init(%q) error: %v", root, err)
		}

		trickyDir := filepath.Join(child, "devbox.json")
		perm := fs.FileMode(0o777)
		if err := os.Mkdir(trickyDir, perm); err != nil {
			t.Fatalf("Mkdir(%q, %O) error: %v", trickyDir, perm, err)
		}

		cfg, err := Find(child)
		if errors.Is(err, errIsDirectory) {
			t.Fatalf("Find(%q) did not ignore a directory named devbox.json: %v", child, err)
		}
		if err != nil {
			t.Fatalf("Find(%q) error: %v", child, err)
		}
		gotDir := filepath.Dir(cfg.Root.AbsRootPath)
		if gotDir != root {
			t.Errorf("filepath.Dir(cfg.Root.AbsRootPath) = %q, want %q", gotDir, root)
		}
	})
	t.Run("ExactFile", func(t *testing.T) {
		root, _, _ := mkNestedDirs(t)
		if _, err := Init(root); err != nil {
			t.Fatalf("Init(%q) error: %v", root, err)
		}

		path := filepath.Join(root, "devbox.json")
		cfg, err := Find(path)
		if err != nil {
			t.Fatalf("Find(%q) error: %v", path, err)
		}
		if cfg.Root.AbsRootPath != path {
			t.Errorf("cfg.Root.AbsRootPath = %q, want %q", cfg.Root.AbsRootPath, path)
		}
	})
}

func TestFindError(t *testing.T) {
	t.Run("NotExist", func(t *testing.T) {
		root, _, _ := mkNestedDirs(t)
		if _, err := Init(root); err != nil {
			t.Fatalf("Init(%q) error: %v", root, err)
		}

		path := filepath.Join(root, "notafile.json")
		cfg, err := Find(path)
		if err == nil {
			t.Fatalf("Find(%q) = %q, want error", path, cfg.Root.AbsRootPath)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			t.Error("errors.Is(err, fs.ErrNotExist) = false, want true")
		}
		if errors.Is(err, ErrNotFound) {
			t.Error("errors.Is(err, ErrNotFound) = true, want false")
		}
	})
	t.Run("NotFound", func(t *testing.T) {
		root, child, _ := mkNestedDirs(t)
		if _, err := Init(child); err != nil {
			t.Fatalf("Init(%q) error: %v", root, err)
		}

		cfg, err := Find(root)
		if err == nil {
			t.Fatalf("Find(%q) = %q, want error", root, cfg.Root.AbsRootPath)
		}
		if !errors.Is(err, ErrNotFound) {
			t.Error("errors.Is(err, ErrNotFound) = false, want true")
		}
	})
	t.Run("Permissions", func(t *testing.T) {
		root, child, _ := mkNestedDirs(t)
		if _, err := Init(root); err != nil {
			t.Fatalf("Init(%q) error: %v", root, err)
		}
		if _, err := Init(child); err != nil {
			t.Fatalf("Init(%q) error: %v", child, err)
		}
		path := filepath.Join(child, "devbox.json")
		if err := os.Chmod(path, 0o000); err != nil {
			t.Fatalf("os.Chmod(%q, 0o000) error: %v", path, err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o666) })

		cfg, err := Find(child)
		if err == nil {
			t.Fatalf("Find(%q) = %q, want error", child, cfg.Root.AbsRootPath)
		}
		if !errors.Is(err, fs.ErrPermission) {
			t.Error("errors.Is(err, fs.ErrPermission) = false, want true")
		}
	})
	t.Run("ExactFileBadSyntax", func(t *testing.T) {
		root, _, _ := mkNestedDirs(t)

		var (
			path = filepath.Join(root, "devbox.json")
			data = []byte("this isn't json!")
			perm = fs.FileMode(0o666)
		)
		if err := os.WriteFile(path, data, perm); err != nil {
			t.Fatalf("os.WriteFile(%q, []byte(%q), %O) error: %v", path, data, perm, err)
		}

		cfg, err := Find(path)
		if err == nil {
			t.Fatalf("Find(%q) = %q, want error", path, cfg.Root.AbsRootPath)
		}
	})
	t.Run("ExactFilePermissions", func(t *testing.T) {
		root, _, _ := mkNestedDirs(t)
		if _, err := Init(root); err != nil {
			t.Fatalf("Init(%q) error: %v", root, err)
		}
		path := filepath.Join(root, "devbox.json")
		if err := os.Chmod(path, 0o000); err != nil {
			t.Fatalf("os.Chmod(%q, 0o000) error: %v", path, err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o666) })

		cfg, err := Find(path)
		if err == nil {
			t.Fatalf("Find(%q) = %q, want error", path, cfg.Root.AbsRootPath)
		}
		if !errors.Is(err, fs.ErrPermission) {
			t.Error("errors.Is(err, fs.ErrPermission) = false, want true")
		}
	})
}

func TestJSONCConfig(t *testing.T) {
	const jsonc = "{\n  // devbox lets you comment your config\n  \"packages\": []\n}\n"

	t.Run("OpenDiscoversJSONC", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, configfile.AltName)
		if err := os.WriteFile(path, []byte(jsonc), 0o644); err != nil {
			t.Fatal(err)
		}

		cfg, err := Open(dir)
		if err != nil {
			t.Fatalf("Open(%q) error: %v", dir, err)
		}
		if cfg.Root.AbsRootPath != path {
			t.Errorf("cfg.Root.AbsRootPath = %q, want %q", cfg.Root.AbsRootPath, path)
		}
	})

	t.Run("FindDiscoversJSONCInParent", func(t *testing.T) {
		root, child, _ := mkNestedDirs(t)
		path := filepath.Join(root, configfile.AltName)
		if err := os.WriteFile(path, []byte(jsonc), 0o644); err != nil {
			t.Fatal(err)
		}

		cfg, err := Find(child)
		if err != nil {
			t.Fatalf("Find(%q) error: %v", child, err)
		}
		if cfg.Root.AbsRootPath != path {
			t.Errorf("cfg.Root.AbsRootPath = %q, want %q", cfg.Root.AbsRootPath, path)
		}
	})

	t.Run("DefaultNameWinsWhenBothExist", func(t *testing.T) {
		dir := t.TempDir()
		jsonPath := filepath.Join(dir, configfile.DefaultName)
		if err := os.WriteFile(jsonPath, []byte(`{"packages": []}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, configfile.AltName), []byte(jsonc), 0o644); err != nil {
			t.Fatal(err)
		}

		cfg, err := Open(dir)
		if err != nil {
			t.Fatalf("Open(%q) error: %v", dir, err)
		}
		if cfg.Root.AbsRootPath != jsonPath {
			t.Errorf("cfg.Root.AbsRootPath = %q, want %q", cfg.Root.AbsRootPath, jsonPath)
		}
	})

	t.Run("SaveWritesBackToJSONC", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, configfile.AltName)
		if err := os.WriteFile(path, []byte(jsonc), 0o644); err != nil {
			t.Fatal(err)
		}

		cfg, err := Open(dir)
		if err != nil {
			t.Fatalf("Open(%q) error: %v", dir, err)
		}
		if err := cfg.Root.SaveTo(dir); err != nil {
			t.Fatalf("SaveTo(%q) error: %v", dir, err)
		}

		// Saving must write back to devbox.jsonc, not create a devbox.json.
		if _, err := os.Stat(filepath.Join(dir, configfile.DefaultName)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("SaveTo created a %s; want it to update %s in place",
				configfile.DefaultName, configfile.AltName)
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("os.Stat(%q) after save: %v", path, err)
		}
	})
}

// mkNestedDirs sets up a nested directory structure for Find and Open tests.
func mkNestedDirs(t *testing.T) (root, child, nested string) {
	t.Helper()

	root = t.TempDir()
	child = filepath.Join(root, "child")
	nested = filepath.Join(child, "nested")
	t.Cleanup(func() { _ = os.RemoveAll(root) })

	perm := fs.FileMode(0o777)
	if err := os.MkdirAll(nested, perm); err != nil {
		t.Fatalf("os.MkdirAll(%q, %O) error: %v", nested, perm, err)
	}
	return root, child, nested
}

// mkConfigSubdir creates a .config subdirectory inside dir and returns its
// path, for tests that store devbox.json under .config.
func mkConfigSubdir(t *testing.T, dir string) string {
	t.Helper()

	configDir := filepath.Join(dir, configfile.ConfigSubdir)
	perm := fs.FileMode(0o777)
	if err := os.MkdirAll(configDir, perm); err != nil {
		t.Fatalf("os.MkdirAll(%q, %O) error: %v", configDir, perm, err)
	}
	return configDir
}

func TestAliases(t *testing.T) {
	dir := t.TempDir()
	cfgJSON := `{
  "shell": {
    "init_hook": "echo hi"
  },
  "aliases": {
    "ll": "ls -la",
    "gs": "git status"
  }
}`
	if err := os.WriteFile(filepath.Join(dir, configfile.DefaultName), []byte(cfgJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Open(dir)
	if err != nil {
		t.Fatalf("Open error: %v", err)
	}
	got := cfg.Aliases()
	want := map[string]string{"ll": "ls -la", "gs": "git status"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Aliases() mismatch (-want +got):\n%s", diff)
	}
}

func TestAliasesEmpty(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(dir, configfile.DefaultName),
		[]byte(`{"shell": {"init_hook": "echo hi"}}`),
		0o644,
	); err != nil {
		t.Fatal(err)
	}
	cfg, err := Open(dir)
	if err != nil {
		t.Fatalf("Open error: %v", err)
	}
	if got := cfg.Aliases(); len(got) != 0 {
		t.Errorf("Aliases() = %v, want empty", got)
	}
}

func TestAliasesInvalid(t *testing.T) {
	tests := map[string]string{
		"empty name":         `{"aliases": {"": "ls -la"}}`,
		"whitespace name":    `{"aliases": {"bad name": "ls -la"}}`,
		"empty command":      `{"aliases": {"ll": ""}}`,
		"whitespace command": `{"aliases": {"ll": "   "}}`,
	}
	for name, cfgJSON := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(
				filepath.Join(dir, configfile.DefaultName), []byte(cfgJSON), 0o644,
			); err != nil {
				t.Fatal(err)
			}
			if _, err := Open(dir); err == nil {
				t.Errorf("Open(%q) succeeded, want validation error", cfgJSON)
			}
		})
	}
}

// TestExampleLocalPluginAliases loads the examples/plugins/local project and
// verifies that aliases defined in the plugin are merged into the parent
// config, and that an alias defined in the parent overrides the plugin's.
func TestExampleLocalPluginAliases(t *testing.T) {
	exampleDir, err := filepath.Abs(
		filepath.Join("..", "..", "examples", "plugins", "local"),
	)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := Open(exampleDir)
	if err != nil {
		t.Fatalf("Open(%q) error: %v", exampleDir, err)
	}

	lockfile, err := lock.GetFile(&testLockProject{dir: exampleDir})
	if err != nil {
		t.Fatalf("lock.GetFile error: %v", err)
	}
	if err := cfg.LoadRecursive(lockfile); err != nil {
		t.Fatalf("LoadRecursive error: %v", err)
	}

	want := map[string]string{
		// Parent devbox.json overrides the plugin's "greet" alias.
		"greet": "echo greeting-from-parent",
		// "plugin_only" is contributed solely by the plugin.
		"plugin_only": "echo from-plugin",
	}
	if diff := cmp.Diff(want, cfg.Aliases()); diff != "" {
		t.Errorf("Aliases() mismatch (-want +got):\n%s", diff)
	}
}

func TestDefault(t *testing.T) {
	path := filepath.Join(t.TempDir())
	cfg := DefaultConfig()
	inBytes := cfg.Root.Bytes()
	if _, err := hujson.Parse(inBytes); err != nil {
		t.Fatalf("default config JSON is invalid: %v\n%s", err, inBytes)
	}
	err := cfg.Root.SaveTo(path)
	if err != nil {
		t.Fatal("got save error:", err)
	}
	out, err := Open(filepath.Join(path, configfile.DefaultName))
	if err != nil {
		t.Fatal("got load error:", err)
	}
	if diff := cmp.Diff(
		cfg,
		out,
		cmpopts.IgnoreUnexported(configfile.ConfigFile{}, configfile.PackagesMutator{}, Config{}),
		cmpopts.IgnoreFields(configfile.ConfigFile{}, "AbsRootPath"),
	); diff != "" {
		t.Errorf("configs not equal (-in +out):\n%s", diff)
	}

	outBytes := out.Root.Bytes()
	if _, err := hujson.Parse(outBytes); err != nil {
		t.Fatalf("loaded default config JSON is invalid: %v\n%s", err, outBytes)
	}
	if string(inBytes) != string(outBytes) {
		t.Errorf("got different JSON after load/save/load:\ninput:\n%s\noutput:\n%s", inBytes, outBytes)
	}
}

// TestPackagesDoesNotDedupDistinctGitFlakes is a regression test for issue
// #2704. Two git flake references that point at the same repository but
// different subdirectories (via the "dir" query parameter) are distinct
// inputs and must both be preserved by Config.Packages(). Previously they
// were deduplicated because the "@" in the "git@host" portion of the URL was
// mistaken for a version delimiter, giving both packages the same parsed name.
func TestPackagesDoesNotDedupDistinctGitFlakes(t *testing.T) {
	pkgA := "git+ssh://git@gitlab.com/org/repo.git?dir=betteralign&ref=master&rev=17d2bedca4884176e0d08078aa42311053e531c2"
	pkgB := "git+ssh://git@gitlab.com/org/repo.git?dir=recovergoroutine&ref=master&rev=593d44945851d912f0c2158c46cc76da445adc43"

	jsonConfig := fmt.Sprintf(`{"packages":[%q,%q]}`, pkgA, pkgB)
	cfg, err := loadBytes([]byte(jsonConfig))
	if err != nil {
		t.Fatalf("load error: %v", err)
	}

	packages := cfg.Packages(false /*includeRemovedTriggerPackages*/)
	got := make([]string, len(packages))
	for i, p := range packages {
		got[i] = p.VersionedName()
	}

	want := []string{pkgA, pkgB}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Config.Packages() dropped a distinct git flake input (-want +got):\n%s", diff)
	}
}

func TestOSExpandIfPossible(t *testing.T) {
	tests := []struct {
		name        string
		env         map[string]string
		existingEnv map[string]string
		want        map[string]string
	}{
		{
			name: "basic expansion",
			env: map[string]string{
				"FOO": "$BAR",
				"BAZ": "${QUX}",
			},
			existingEnv: map[string]string{
				"BAR": "bar_value",
				"QUX": "qux_value",
			},
			want: map[string]string{
				"FOO": "bar_value",
				"BAZ": "qux_value",
			},
		},
		{
			name: "missing values remain as template",
			env: map[string]string{
				"FOO": "$BAR",
				"BAZ": "${QUX}",
			},
			existingEnv: map[string]string{
				"BAR": "bar_value",
				// QUX is missing
			},
			want: map[string]string{
				"FOO": "bar_value",
				"BAZ": "${QUX}",
			},
		},
		{
			name: "nil existing env",
			env: map[string]string{
				"FOO": "$BAR",
				"BAZ": "${QUX}",
			},
			existingEnv: nil,
			want: map[string]string{
				"FOO": "${BAR}",
				"BAZ": "${QUX}",
			},
		},
		{
			name: "empty existing env",
			env: map[string]string{
				"FOO": "$BAR",
			},
			existingEnv: map[string]string{},
			want: map[string]string{
				"FOO": "${BAR}",
			},
		},
		{
			name: "mixed literal and variable",
			env: map[string]string{
				"FOO": "prefix_${BAR}_suffix",
			},
			existingEnv: map[string]string{
				"BAR": "bar_value",
			},
			want: map[string]string{
				"FOO": "prefix_bar_value_suffix",
			},
		},
		{
			name: "path special case",
			env: map[string]string{
				"FOO": "/my/config:$FOO",
			},
			existingEnv: map[string]string{
				"FOO": "/my/plugin:$FOO",
			},
			want: map[string]string{
				"FOO": "/my/config:/my/plugin:$FOO",
			},
		},
		{
			name: "default ignored when value is set",
			env: map[string]string{
				"FOO": "${BAR:-default}",
			},
			existingEnv: map[string]string{
				"BAR": "bar_value",
			},
			want: map[string]string{
				"FOO": "bar_value",
			},
		},
		{
			name: "default kept as template when value is missing",
			env: map[string]string{
				"FOO": "${BAR:-default}",
				"BAZ": "prefix_${QUX:-}_suffix",
			},
			existingEnv: map[string]string{},
			want: map[string]string{
				"FOO": "${BAR:-default}",
				"BAZ": "prefix_${QUX:-}_suffix",
			},
		},
		{
			name: "references in default resolved when possible",
			env: map[string]string{
				"FOO": "${MISSING:-$BASE}",
				"BAR": "${MISSING:-${BASE}/x}",
				"BAZ": "${MISSING:-$UNKNOWN}",
			},
			existingEnv: map[string]string{
				"BASE": "base_value",
			},
			want: map[string]string{
				"FOO": "${MISSING:-base_value}",
				"BAR": "${MISSING:-base_value/x}",
				"BAZ": "${MISSING:-${UNKNOWN}}",
			},
		},
		{
			name: "nested braced default with value set",
			env: map[string]string{
				"FOO": "${BAR:-${BAZ}}",
			},
			existingEnv: map[string]string{
				"BAR": "bar_value",
			},
			want: map[string]string{
				"FOO": "bar_value",
			},
		},
		{
			name: "plugin value overrides config default",
			env: map[string]string{
				"PORT": "${PORT:-8080}",
			},
			existingEnv: map[string]string{
				"PORT": "9000",
			},
			want: map[string]string{
				"PORT": "9000",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := OSExpandIfPossible(tt.env, tt.existingEnv)
			if len(got) != len(tt.want) {
				t.Errorf("OSExpandIfPossible() got %v entries, want %v entries", len(got), len(tt.want))
			}
			for k, v := range tt.want {
				if got[k] != v {
					t.Errorf("OSExpandIfPossible() for key %q = %q, want %q", k, got[k], v)
				}
			}
		})
	}
}

// TestLoadRecursiveMultipleBuiltinPluginIncludes is a regression test for
// DEV-16: two explicit built-in plugin includes must not trigger a false
// "circular or duplicate include detected" error.
func TestLoadRecursiveMultipleBuiltinPluginIncludes(t *testing.T) {
	dir := t.TempDir()

	const jsonContent = `{
		"packages": [],
		"include": ["plugin:nodejs", "plugin:python"]
	}`
	path := filepath.Join(dir, "devbox.json")
	if err := os.WriteFile(path, []byte(jsonContent), 0o644); err != nil {
		t.Fatalf("os.WriteFile error: %v", err)
	}

	cfg, err := Open(path)
	if err != nil {
		t.Fatalf("Open error: %v", err)
	}

	lockfile, err := lock.GetFile(&testLockProject{dir: dir})
	if err != nil {
		t.Fatalf("lock.GetFile error: %v", err)
	}

	if err := cfg.LoadRecursive(lockfile); err != nil {
		t.Errorf("LoadRecursive returned unexpected error: %v", err)
	}
}

// testLockProject satisfies the unexported lock.devboxProject interface for tests.
type testLockProject struct {
	dir string
}

func (p *testLockProject) ConfigHash() (string, error)    { return "", nil }
func (p *testLockProject) NixConfigHash() (string, error) { return "", nil }

func (p *testLockProject) Stdenv() flake.Ref                                        { return flake.Ref{} }
func (p *testLockProject) AllPackageNamesIncludingRemovedTriggerPackages() []string { return nil }
func (p *testLockProject) ProjectDir() string                                       { return p.dir }

func TestInitRefusesWhenJSONCExists(t *testing.T) {
	dir := t.TempDir()
	jsoncPath := filepath.Join(dir, configfile.AltName)
	if err := os.WriteFile(jsoncPath, []byte("{\n  // comment\n  \"packages\": []\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := Init(dir)
	if !errors.Is(err, fs.ErrExist) {
		t.Fatalf("Init() with existing %s: got err %v, want fs.ErrExist", configfile.AltName, err)
	}
	// Init must not have created a devbox.json that would shadow the jsonc.
	if _, err := os.Stat(filepath.Join(dir, configfile.DefaultName)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Init() created %s next to an existing %s", configfile.DefaultName, configfile.AltName)
	}
}

// TestEnvDefaultsEndToEnd runs both expansion stages: merging plugin/config
// env (OSExpandIfPossible) and then resolving against the inherited
// environment (conf.OSExpandEnvMap).
func TestEnvDefaultsEndToEnd(t *testing.T) {
	pluginEnv := map[string]string{"BASE": "plugin_base"}
	rootEnv := map[string]string{
		"FROM_PLUGIN":  "${MISSING:-$BASE}",
		"FROM_SHELL":   "${SHELL_VAR:-default}",
		"NESTED":       "${MISSING:-${ALSO_MISSING:-deep}}",
		"BRACED":       "${SHELL_VAR:-${BASE}}",
		"SHELL_IN_DEF": "${MISSING:-$SHELL_VAR}",
	}
	merged := OSExpandIfPossible(pluginEnv, map[string]string{})
	maps.Copy(merged, OSExpandIfPossible(rootEnv, merged))

	got := conf.OSExpandEnvMap(merged, map[string]string{"SHELL_VAR": "from_shell"}, "/project")
	want := map[string]string{
		"BASE":         "plugin_base",
		"FROM_PLUGIN":  "plugin_base",
		"FROM_SHELL":   "from_shell",
		"NESTED":       "deep",
		"BRACED":       "from_shell",
		"SHELL_IN_DEF": "from_shell",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("env mismatch (-want +got):\n%s", diff)
	}
}

// Values substituted from plugins into a default must not change where the
// default ends, even if they contain unbalanced braces.
func TestEnvDefaultsWithBracesInPluginValue(t *testing.T) {
	pluginEnv := map[string]string{"BASE": "a}b", "OPEN": "x{y"}
	rootEnv := map[string]string{
		"OVERRIDDEN":   "${OVERRIDE:-$BASE}",
		"OVERRIDDEN2":  "${OVERRIDE:-$OPEN}",
		"BALANCED":     "${OVERRIDE:-${BASE2:-{ok}}}",
		"PLAIN_BRACES": "$BASE",
	}
	merged := OSExpandIfPossible(pluginEnv, map[string]string{})
	maps.Copy(merged, OSExpandIfPossible(rootEnv, merged))

	got := conf.OSExpandEnvMap(merged, map[string]string{"OVERRIDE": "chosen"}, "/project")
	want := map[string]string{
		"BASE":         "a}b",
		"OPEN":         "x{y",
		"OVERRIDDEN":   "chosen",
		"OVERRIDDEN2":  "chosen",
		"BALANCED":     "chosen",
		"PLAIN_BRACES": "a}b",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("env mismatch (-want +got):\n%s", diff)
	}
}
