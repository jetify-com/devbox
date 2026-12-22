package configfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func loadInDir(t *testing.T, dir, jsonConfig string) (*ConfigFile, error) {
	t.Helper()
	cfg, err := LoadBytes([]byte(jsonConfig))
	if err != nil {
		t.Fatalf("LoadBytes error: %v", err)
	}
	cfg.AbsRootPath = filepath.Join(dir, DefaultName)
	return cfg, cfg.ResolveVersionFiles()
}

func TestResolveVersionFiles(t *testing.T) {
	testCases := []struct {
		name        string
		fileContent string
		want        string
	}{
		{"major", "22", "22"},
		{"major-minor", "1.20\n", "1.20"},
		{"semver", "1.2.3", "1.2.3"},
		{"whitespace", "  1.2.3  \n", "1.2.3"},
		{"v-prefix", "v1.2.3\n", "1.2.3"},
		{"comments-and-blank-lines", "# pinned\n\n1.24.0\n", "1.24.0"},
		{"leading-blank-lines", "\n\n\n1.24.0", "1.24.0"},
		{"trailing-blank-lines", "1.24.0\n\n\n", "1.24.0"},
		{"crlf", "1.24.0\r\n", "1.24.0"},
		{"crlf-with-comment", "# pinned\r\n\r\n1.24.0\r\n", "1.24.0"},
		{"cr", "# pinned\r1.24.0\r", "1.24.0"},
		{"tabs", "\t1.24.0\t\n", "1.24.0"},
		{"utf8-bom", "\ufeff1.24.0\r\n", "1.24.0"},
		{"pre-release", "1.0.0-alpha.1\n", "1.0.0-alpha.1"},
		{"build-metadata", "1.0.0+build.123\n", "1.0.0+build.123"},
		{"pre-release-and-build", "1.0.0-beta.1+build.456\n", "1.0.0-beta.1+build.456"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, ".go-version"), testCase.fileContent)

			cfg, err := loadInDir(t, dir, `{"packages":{"go":".go-version","python":"latest"}}`)
			if err != nil {
				t.Fatalf("ResolveVersionFiles error: %v", err)
			}
			pkgs := cfg.TopLevelPackages()
			if got := pkgs[0].Version; got != testCase.want {
				t.Errorf("go version = %q, want %q", got, testCase.want)
			}
			if got := pkgs[1].Version; got != "latest" {
				t.Errorf("python version = %q, want %q", got, "latest")
			}
		})
	}
}

func TestResolveVersionFilesPaths(t *testing.T) {
	t.Run("relative-to-config-not-working-dir", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, ".go-version"), "1.24.0\n")

		// A version file with the same name in the working directory must be
		// ignored.
		wd := t.TempDir()
		writeFile(t, filepath.Join(wd, ".go-version"), "1.10.0\n")
		t.Chdir(wd)

		cfg, err := loadInDir(t, dir, `{"packages":{"go":".go-version"}}`)
		if err != nil {
			t.Fatalf("ResolveVersionFiles error: %v", err)
		}
		if got := cfg.TopLevelPackages()[0].Version; got != "1.24.0" {
			t.Errorf("version = %q, want %q", got, "1.24.0")
		}
	})

	t.Run("subdirectory", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "versions", "go"), "1.24.0\n")

		cfg, err := loadInDir(t, dir, `{"packages":{"go":{"version":"./versions/go"}}}`)
		if err != nil {
			t.Fatalf("ResolveVersionFiles error: %v", err)
		}
		if got := cfg.TopLevelPackages()[0].Version; got != "1.24.0" {
			t.Errorf("version = %q, want %q", got, "1.24.0")
		}
	})

	t.Run("parent-directory", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, "app")
		writeFile(t, filepath.Join(root, ".go-version"), "1.24.0\n")

		cfg, err := loadInDir(t, dir, `{"packages":{"go":"../.go-version"}}`)
		if err != nil {
			t.Fatalf("ResolveVersionFiles error: %v", err)
		}
		if got := cfg.TopLevelPackages()[0].Version; got != "1.24.0" {
			t.Errorf("version = %q, want %q", got, "1.24.0")
		}
	})

	t.Run("home-directory", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		writeFile(t, filepath.Join(home, "versions", "go"), "1.24.0\n")

		cfg, err := loadInDir(t, t.TempDir(), `{"packages":{"go":"~/versions/go"}}`)
		if err != nil {
			t.Fatalf("ResolveVersionFiles error: %v", err)
		}
		if got := cfg.TopLevelPackages()[0].Version; got != "1.24.0" {
			t.Errorf("version = %q, want %q", got, "1.24.0")
		}
	})

	t.Run("absolute", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "go-version")
		writeFile(t, path, "1.24.0\n")

		cfg, err := loadInDir(t, t.TempDir(), fmt.Sprintf(`{"packages":{"go":%q}}`, path))
		if err != nil {
			t.Fatalf("ResolveVersionFiles error: %v", err)
		}
		if got := cfg.TopLevelPackages()[0].Version; got != "1.24.0" {
			t.Errorf("version = %q, want %q", got, "1.24.0")
		}
	})

	t.Run("config-without-path-is-not-resolved", func(t *testing.T) {
		cfg, err := LoadBytes([]byte(`{"packages":{"go":".go-version"}}`))
		if err != nil {
			t.Fatal(err)
		}
		if err := cfg.ResolveVersionFiles(); err != nil {
			t.Fatalf("ResolveVersionFiles error: %v", err)
		}
		if got := cfg.TopLevelPackages()[0].Version; got != ".go-version" {
			t.Errorf("version = %q, want %q", got, ".go-version")
		}
	})
}

func TestResolveVersionFilesErrors(t *testing.T) {
	testCases := []struct {
		name    string
		setup   func(t *testing.T, dir string)
		version string
		wantErr string
	}{
		{
			name:    "missing-file",
			version: ".go-version",
			wantErr: "no such file",
		},
		{
			name: "no-version-in-file",
			setup: func(t *testing.T, dir string) {
				writeFile(t, filepath.Join(dir, ".go-version"), "hello world\n")
			},
			version: ".go-version",
			wantErr: "does not contain a version",
		},
		{
			name: "empty-file",
			setup: func(t *testing.T, dir string) {
				writeFile(t, filepath.Join(dir, ".go-version"), "")
			},
			version: ".go-version",
			wantErr: "does not contain a version",
		},
		{
			name: "directory",
			setup: func(t *testing.T, dir string) {
				if err := os.Mkdir(filepath.Join(dir, ".go-version"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			version: ".go-version",
			wantErr: "not a regular file",
		},
		{
			name: "named-pipe",
			setup: func(t *testing.T, dir string) {
				if err := syscall.Mkfifo(filepath.Join(dir, ".go-version"), 0o644); err != nil {
					t.Skipf("mkfifo: %v", err)
				}
			},
			version: ".go-version",
			wantErr: "not a regular file",
		},
		{
			name:    "device",
			version: "/dev/zero",
			wantErr: "not a regular file",
		},
		{
			name: "too-large",
			setup: func(t *testing.T, dir string) {
				writeFile(t, filepath.Join(dir, ".go-version"), strings.Repeat("1", maxVersionFileSize+1))
			},
			version: ".go-version",
			wantErr: "larger than",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dir := t.TempDir()
			if testCase.setup != nil {
				testCase.setup(t, dir)
			}

			_, err := loadInDir(t, dir, fmt.Sprintf(`{"packages":{"go":%q}}`, testCase.version))
			if err == nil {
				t.Fatal("ResolveVersionFiles succeeded, want error")
			}
			if !strings.Contains(err.Error(), testCase.wantErr) {
				t.Errorf("error = %q, want it to contain %q", err, testCase.wantErr)
			}
			if errors.Is(err, os.ErrNotExist) {
				t.Errorf("error must not match os.ErrNotExist, or the config search treats the config as missing")
			}
		})
	}
}

func TestIsVersionFileRef(t *testing.T) {
	for version, want := range map[string]bool{
		"":             false,
		"latest":       false,
		"1.20":         false,
		"1.0.0-beta":   false,
		".go-version":  true,
		"./go-version": true,
		"../versions":  true,
		"versions/go":  true,
		"/abs/version": true,
		"~/version":    true,
	} {
		if got := isVersionFileRef(version); got != want {
			t.Errorf("isVersionFileRef(%q) = %v, want %v", version, got, want)
		}
	}
}

func TestResolveToolVersions(t *testing.T) {
	toolVersions := `# asdf and mise versions
golang 1.24.0
nodejs 22.11.0 20.18.0 # fallback version
python 3.12.7
ruby system
terraform    1.9.8
`
	crlfToolVersions := "\ufeffgolang 1.24.0\r\nnodejs 22.11.0\r\n"
	testCases := []struct {
		name    string
		content string
		pkg     string
		want    string
		wantErr string
	}{
		{name: "same-name", pkg: "terraform", want: "1.9.8"},
		{name: "go-alias", pkg: "go", want: "1.24.0"},
		{name: "first-of-several-versions", pkg: "nodejs", want: "22.11.0"},
		{name: "python3-alias", pkg: "python3", want: "3.12.7"},
		{name: "not-a-version", pkg: "ruby", wantErr: `found "system"`},
		{name: "not-listed", pkg: "rustc", wantErr: "no version listed for rustc"},
		{name: "crlf-and-bom", content: crlfToolVersions, pkg: "go", want: "1.24.0"},
		{name: "crlf-last-line", content: crlfToolVersions, pkg: "nodejs", want: "22.11.0"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dir := t.TempDir()
			content := toolVersions
			if testCase.content != "" {
				content = testCase.content
			}
			writeFile(t, filepath.Join(dir, ".tool-versions"), content)

			cfg, err := loadInDir(t, dir,
				fmt.Sprintf(`{"packages":{%q:".tool-versions"}}`, testCase.pkg))
			if testCase.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), testCase.wantErr) {
					t.Fatalf("error = %v, want it to contain %q", err, testCase.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveVersionFiles error: %v", err)
			}
			if got := cfg.TopLevelPackages()[0].Version; got != testCase.want {
				t.Errorf("version = %q, want %q", got, testCase.want)
			}
		})
	}
}
