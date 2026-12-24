// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package devbox

import (
	"errors"
	"flag"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"go.jetify.com/devbox/internal/devbox/devopt"
	"go.jetify.com/devbox/internal/devconfig"
	"go.jetify.com/devbox/internal/envir"
	"go.jetify.com/devbox/internal/shellgen"
	"go.jetify.com/devbox/internal/xdg"
)

// updateFlag overwrites golden files with the new test results.
var updateFlag = flag.Bool("update", false, "update the golden files with the test results")

func TestWriteDevboxShellrc(t *testing.T) {
	testdirs, err := filepath.Glob("testdata/shellrc/*")
	if err != nil {
		t.Fatal("Error globbing testdata:", err)
	}
	testWriteDevboxShellrc(t, testdirs)
}

func testWriteDevboxShellrc(t *testing.T, testdirs []string) {
	projectDir := "/path/to/projectDir"

	// Load up all the necessary data from each internal/nix/testdata/shellrc directory
	// into a slice of tests cases.
	tests := make([]struct {
		name            string
		env             map[string]string
		hooksFilePath   string
		shellrcPath     string
		goldShellrcPath string
		goldShellrc     []byte
	}, len(testdirs))
	var err error
	for i, path := range testdirs {
		test := &tests[i]
		test.name = filepath.Base(path)
		if b, err := os.ReadFile(filepath.Join(path, "env")); err == nil {
			test.env = envir.PairsToMap(strings.Split(string(b), "\n"))
		}

		test.hooksFilePath = shellgen.ScriptPath(projectDir, shellgen.HooksFilename)

		test.shellrcPath = filepath.Join(path, "shellrc")
		if _, err := os.Stat(test.shellrcPath); errors.Is(err, fs.ErrNotExist) {
			test.shellrcPath = ""
		}
		test.goldShellrcPath = filepath.Join(path, "shellrc.golden")
		test.goldShellrc, err = os.ReadFile(test.goldShellrcPath)
		if err != nil {
			t.Fatal("Got error reading golden file:", err)
		}
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s := &DevboxShell{
				devbox:          &Devbox{projectDir: projectDir},
				env:             test.env,
				projectDir:      "/path/to/projectDir",
				userShellrcPath: test.shellrcPath,
			}
			// Set shell name based on test name for zsh tests
			if strings.Contains(test.name, "zsh") {
				s.name = shZsh
			}
			gotPath, err := s.writeDevboxShellrc()
			if err != nil {
				t.Fatal("Got writeDevboxShellrc error:", err)
			}
			gotShellrc, err := os.ReadFile(gotPath)
			if err != nil {
				t.Fatalf("Got error reading generated shellrc at %s: %v", gotPath, err)
			}

			// Overwrite the golden file if the -update flag was
			// set, and then proceed normally. The test should
			// always pass in this case.
			if *updateFlag {
				err = os.WriteFile(test.goldShellrcPath, gotShellrc, 0o666)
				if err != nil {
					t.Error("Error updating golden files:", err)
				}
			}
			goldShellrc, err := os.ReadFile(test.goldShellrcPath)
			if err != nil {
				t.Fatal("Got error reading golden file:", err)
			}
			diff := cmp.Diff(goldShellrc, gotShellrc)
			if diff != "" {
				t.Errorf(strings.TrimSpace(`
Generated shellrc != shellrc.golden (-shellrc.golden +shellrc):

	%s
If the new shellrc is correct, you can update the golden file with:

	go test -run "^%s$" -update`), diff, t.Name())
			}
		})
	}
}

func TestWriteDevboxShellrcAliases(t *testing.T) {
	cfgJSON := `{
  "shell": {
    "init_hook": "echo hi"
  },
  "aliases": {
    "ll": "ls -la",
    "gs": "git status",
    "say": "echo it's here"
  }
}`
	dir := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(dir, "devbox.json"), []byte(cfgJSON), 0o644,
	); err != nil {
		t.Fatal(err)
	}
	cfg, err := devconfig.Open(dir)
	if err != nil {
		t.Fatalf("Open config error: %v", err)
	}

	tests := []struct {
		shell name
		want  []string
	}{
		{
			shell: shBash,
			want: []string{
				`alias gs='git status'`,
				`alias ll='ls -la'`,
				`alias say='echo it'\''s here'`,
			},
		},
		{
			shell: shFish,
			want: []string{
				`alias gs='git status'`,
				`alias ll='ls -la'`,
				`alias say='echo it\'s here'`,
			},
		},
	}

	for _, test := range tests {
		t.Run(string(test.shell), func(t *testing.T) {
			s := &DevboxShell{
				devbox:     &Devbox{projectDir: dir, cfg: cfg},
				projectDir: dir,
				name:       test.shell,
			}
			path, err := s.writeDevboxShellrc()
			if err != nil {
				t.Fatalf("writeDevboxShellrc error: %v", err)
			}
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			got := string(b)

			// Aliases must appear after the init hook is sourced.
			hookIdx := strings.Index(got, ".hooks")
			if hookIdx < 0 {
				t.Fatalf("hooks not sourced in shellrc:\n%s", got)
			}
			for _, line := range test.want {
				idx := strings.Index(got, line)
				if idx < 0 {
					t.Errorf("expected alias line %q in shellrc:\n%s", line, got)
					continue
				}
				if idx < hookIdx {
					t.Errorf("alias %q injected before init hook was sourced", line)
				}
			}
		})
	}
}

// Runs the generated shellrc in a project whose path has characters that are
// special in quotes.
func TestWriteDevboxShellrcSpecialCharsInPaths(t *testing.T) {
	for _, shell := range []name{shBash, shZsh, shKsh, shFish} {
		t.Run(string(shell), func(t *testing.T) {
			shellPath, err := exec.LookPath(string(shell))
			if err != nil {
				t.Skip(err)
			}
			t.Setenv("SHELL", shellPath)
			t.Setenv("FISH_VERSION", "")
			t.Setenv("DEVBOX_NO_PROMPT", "1")
			t.Setenv("devbox_no_prompt", "1")
			t.Setenv("HOME", t.TempDir())
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())

			dir := filepath.Join(t.TempDir(), "it's $HOME `x` \"q\" \\\\ é")
			writeFile := func(path, content string, perm os.FileMode) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), perm); err != nil {
					t.Fatal(err)
				}
			}
			writeFile(filepath.Join(dir, "userrc"), "echo userrc\n", 0o644)
			writeFile(shellgen.ScriptPath(dir, shellgen.HooksFilename), "printf 'hook:%s\\n' \"$PWD\"\n", 0o644)

			// The refresh command evals what devbox prints. Print
			// nothing, and record the directory it was given.
			bin := t.TempDir()
			writeFile(filepath.Join(bin, "devbox"), "#!/bin/sh\nprintf %s \"$4\" >\"$REFRESH_DIR_FILE\"\n", 0o755)
			t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))
			refreshDirFile := filepath.Join(t.TempDir(), "dir")
			t.Setenv("REFRESH_DIR_FILE", refreshDirFile)

			devboxShell := &DevboxShell{
				devbox:      &Devbox{projectDir: dir},
				projectDir:  dir,
				name:        shell,
				historyFile: filepath.Join(dir, "history"),
			}
			want := "hook:" + dir + "\n"
			script := "source $argv[1]; eval $" + devboxShell.devbox.refreshAliasEnvVar()
			if shell != shFish {
				devboxShell.userShellrcPath = filepath.Join(dir, "userrc")
				want = "userrc\n" + want + "history:" + devboxShell.historyFile + "\n"
				// A function, because zsh's rc file uses `local`.
				script = `rc() { . "$1"; }; rc "$1"; printf 'history:%s\n' "$HISTFILE"; eval "$` +
					devboxShell.devbox.refreshAliasEnvVar() + `"`
			}
			rcPath, err := devboxShell.writeDevboxShellrc()
			if err != nil {
				t.Fatal("Got writeDevboxShellrc error:", err)
			}

			args := []string{"-c", script, rcPath}
			if shell != shFish {
				args = []string{"-c", script, "sh", rcPath}
			}
			cmd := exec.Command(shellPath, args...)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("Got error running the shellrc: %v\n%s", err, out)
			}
			if diff := cmp.Diff(want, string(out)); diff != "" {
				t.Errorf("Wrong shellrc output (-want +got):\n%s", diff)
			}
			got, err := os.ReadFile(refreshDirFile)
			if err != nil {
				t.Fatal("The refresh command didn't run devbox:", err)
			}
			if diff := cmp.Diff(dir, string(got)); diff != "" {
				t.Errorf("Wrong directory in the refresh command (-want +got):\n%s", diff)
			}
		})
	}
}

func TestShellPath(t *testing.T) {
	tests := []struct {
		name     string
		envOpts  devopt.EnvOptions
		expected string
		env      map[string]string
	}{
		{
			name: "pure mode enabled",
			envOpts: devopt.EnvOptions{
				Pure: true,
			},
			expected: `^/nix/store/.*/bin/bash$`,
		},
		{
			name: "pure mode disabled",
			envOpts: devopt.EnvOptions{
				Pure: false,
			},
			env: map[string]string{
				envir.Shell: "/usr/local/bin/bash",
			},
			expected: "^/usr/local/bin/bash$",
		},
		{
			name: "path is cleaned",
			env: map[string]string{
				envir.Shell: "/usr/local//bin/../bin/bash",
			},
			expected: "^/usr/local/bin/bash$",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for k, v := range test.env {
				t.Setenv(k, v)
			}
			tmpDir := t.TempDir()
			err := InitConfig(tmpDir)
			if err != nil {
				t.Fatal("Got InitConfig error:", err)
			}
			d, err := Open(&devopt.Opts{
				Dir:    tmpDir,
				Stderr: os.Stderr,
			})
			if err != nil {
				t.Fatal("Got Open error:", err)
			}
			gotPath, err := d.shellPath(test.envOpts)
			if err != nil {
				t.Fatal("Got shellPath error:", err)
			}
			matched, err := regexp.MatchString(test.expected, gotPath)
			if err != nil {
				t.Fatal("Got regexp.MatchString error:", err)
			}
			if !matched {
				t.Errorf("Expected shell path %s, but got %s", test.expected, gotPath)
			}
		})
	}
}

func TestShellRCOverridesPathWithSpace(t *testing.T) {
	shellrc := "/tmp/my dir/devbox123/.bashrc"
	tests := []struct {
		name     name
		wantEnv  map[string]string
		wantArgs []string
	}{
		{name: shBash, wantArgs: []string{"--rcfile", shellrc}},
		{name: shZsh, wantEnv: map[string]string{"ZDOTDIR": "/tmp/my dir/devbox123"}},
		{name: shKsh, wantEnv: map[string]string{"ENV": shellrc}},
		{name: shPosix, wantEnv: map[string]string{"ENV": shellrc}},
		{name: shFish, wantArgs: []string{"-C", ". '" + shellrc + "'"}},
	}
	for _, tt := range tests {
		t.Run(string(tt.name), func(t *testing.T) {
			s := &DevboxShell{name: tt.name}
			gotEnv, gotArgs := s.shellRCOverrides(shellrc)
			if diff := cmp.Diff(tt.wantEnv, gotEnv); diff != "" {
				t.Errorf("extraEnv mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantArgs, gotArgs); diff != "" {
				t.Errorf("extraArgs mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestInitShellBinaryFields(t *testing.T) {
	tests := []struct {
		name               string
		path               string
		env                map[string]string
		expectedName       name
		expectedRcPath     string
		expectedRcPathBase string
	}{
		{
			name:               "bash shell",
			path:               "/usr/bin/bash",
			expectedName:       shBash,
			expectedRcPathBase: ".bashrc",
		},
		{
			name:               "zsh shell without ZDOTDIR",
			path:               "/usr/bin/zsh",
			expectedName:       shZsh,
			expectedRcPathBase: ".zshrc",
		},
		{
			name: "zsh shell with ZDOTDIR",
			path: "/usr/bin/zsh",
			env: map[string]string{
				"ZDOTDIR": "/custom/zsh/config",
			},
			expectedName:   shZsh,
			expectedRcPath: "/custom/zsh/config/.zshrc",
		},
		{
			name:               "ksh shell",
			path:               "/usr/bin/ksh",
			expectedName:       shKsh,
			expectedRcPathBase: ".kshrc",
		},
		{
			name:           "fish shell",
			path:           "/usr/bin/fish",
			expectedName:   shFish,
			expectedRcPath: xdg.ConfigSubpath("fish/config.fish"),
		},
		{
			name:           "dash shell",
			path:           "/usr/bin/dash",
			expectedName:   shPosix,
			expectedRcPath: ".shinit",
		},
		{
			name:           "sh shell",
			path:           "/bin/sh",
			expectedName:   shPosix,
			expectedRcPath: ".shinit",
		},
		{
			name:           "sh login shell",
			path:           "-sh",
			expectedName:   shPosix,
			expectedRcPath: ".shinit",
		},
		{
			name:               "unknown shell",
			path:               "/usr/bin/unknown",
			expectedName:       shUnknown,
			expectedRcPathBase: "",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Set up environment variables
			for k, v := range test.env {
				t.Setenv(k, v)
			}

			shell := initShellBinaryFields(test.path)

			if shell.name != test.expectedName {
				t.Errorf("Expected shell name %v, got %v", test.expectedName, shell.name)
			}

			if test.expectedRcPath != "" {
				if shell.userShellrcPath != test.expectedRcPath {
					t.Errorf("Expected rc path %s, got %s", test.expectedRcPath, shell.userShellrcPath)
				}
			} else if test.expectedRcPathBase != "" {
				// For tests that expect a path relative to home directory,
				// check that the path ends with the expected basename
				expectedBasename := test.expectedRcPathBase
				actualBasename := filepath.Base(shell.userShellrcPath)
				if actualBasename != expectedBasename {
					t.Errorf("Expected rc path basename %s, got %s (full path: %s)", expectedBasename, actualBasename, shell.userShellrcPath)
				}
			}
		})
	}
}

func TestSetupShellStartupFiles(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a mock zsh shell
	shell := &DevboxShell{
		name:            shZsh,
		userShellrcPath: filepath.Join(tmpDir, ".zshrc"),
	}

	// Create some test zsh startup files
	startupFiles := []string{".zshenv", ".zprofile", ".zlogin", ".zlogout", ".zimrc"}
	for _, filename := range startupFiles {
		filePath := filepath.Join(tmpDir, filename)
		err := os.WriteFile(filePath, []byte("# Test content for "+filename), 0o644)
		if err != nil {
			t.Fatalf("Failed to create test file %s: %v", filename, err)
		}
	}

	// Create a temporary directory for shell settings
	shellSettingsDir := t.TempDir()

	// Call setupShellStartupFiles
	shell.setupShellStartupFiles(shellSettingsDir)

	// Check that all startup files were created in the shell settings directory
	for _, filename := range startupFiles {
		expectedPath := filepath.Join(shellSettingsDir, filename)
		_, err := os.Stat(expectedPath)
		if err != nil {
			t.Errorf("Expected startup file %s to be created, but got error: %v", filename, err)
		}

		// Check that the file contains the expected template content
		content, err := os.ReadFile(expectedPath)
		if err != nil {
			t.Errorf("Failed to read created file %s: %v", filename, err)
			continue
		}

		contentStr := string(content)
		expectedOldPath := filepath.Join(tmpDir, filename)
		if !strings.Contains(contentStr, expectedOldPath) {
			t.Errorf("Expected file %s to contain path %s, but content was: %s", filename, expectedOldPath, contentStr)
		}

		if !strings.Contains(contentStr, "DEVBOX_ZDOTDIR") {
			t.Errorf("Expected file %s to contain ZDOTDIR handling, but content was: %s", filename, contentStr)
		}
	}
}

func TestWriteDevboxShellrcBash(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a test bash rc file
	bashrcPath := filepath.Join(tmpDir, ".bashrc")
	bashrcContent := "# Test bash configuration\nexport TEST_VAR=value"
	err := os.WriteFile(bashrcPath, []byte(bashrcContent), 0o644)
	if err != nil {
		t.Fatalf("Failed to create test .bashrc: %v", err)
	}

	// Create a mock devbox
	devbox := &Devbox{projectDir: "/test/project"}

	// Create a bash shell
	shell := &DevboxShell{
		devbox:          devbox,
		name:            shBash,
		userShellrcPath: bashrcPath,
		projectDir:      "/test/project",
		env:             map[string]string{"TEST_ENV": "test_value"},
	}

	// Write the devbox shellrc
	shellrcPath, err := shell.writeDevboxShellrc()
	if err != nil {
		t.Fatalf("Failed to write devbox shellrc: %v", err)
	}

	// Read and verify the content
	content, err := os.ReadFile(shellrcPath)
	if err != nil {
		t.Fatalf("Failed to read generated shellrc: %v", err)
	}

	contentStr := string(content)

	// Check that it does NOT contain zsh-specific ZDOTDIR handling
	if strings.Contains(contentStr, "DEVBOX_ZDOTDIR") {
		t.Error("Expected shellrc to NOT contain ZDOTDIR handling for bash")
	}

	// Check that it sources the original .bashrc
	if !strings.Contains(contentStr, bashrcPath) {
		t.Error("Expected shellrc to source the original .bashrc file")
	}
}

func TestWriteDevboxShellrcWithZDOTDIR(t *testing.T) {
	tmpDir := t.TempDir()

	// Set up ZDOTDIR environment
	t.Setenv("ZDOTDIR", tmpDir)

	// Create a test zsh rc file in the custom ZDOTDIR
	customZshrcPath := filepath.Join(tmpDir, ".zshrc")
	zshrcContent := "# Custom zsh configuration\nexport CUSTOM_VAR=value"
	err := os.WriteFile(customZshrcPath, []byte(zshrcContent), 0o644)
	if err != nil {
		t.Fatalf("Failed to create test .zshrc: %v", err)
	}

	// Create a mock devbox
	devbox := &Devbox{projectDir: "/test/project"}

	// Create a zsh shell - this should pick up the ZDOTDIR
	shell := initShellBinaryFields("/usr/bin/zsh")
	shell.devbox = devbox
	shell.projectDir = "/test/project"

	if shell.userShellrcPath != customZshrcPath {
		t.Error("Expected shellrc path to respect ZDOTDIR")
	}

	// Write the devbox shellrc
	shellrcPath, err := shell.writeDevboxShellrc()
	if err != nil {
		t.Fatalf("Failed to write devbox shellrc: %v", err)
	}

	// Read and verify the content
	content, err := os.ReadFile(shellrcPath)
	if err != nil {
		t.Fatalf("Failed to read generated shellrc: %v", err)
	}

	contentStr := string(content)
	// Check that it contains zsh-specific ZDOTDIR handling
	if !strings.Contains(contentStr, "DEVBOX_ZDOTDIR") {
		t.Error("Expected shellrc to contain ZDOTDIR handling for zsh")
	}

	// Check that it sources the custom .zshrc
	if !strings.Contains(contentStr, customZshrcPath) {
		t.Error("Expected shellrc to source the custom .zshrc file")
	}
}

// TestWriteDevboxShellrcZDOTDIRWithSpaces guards against a regression where the
// `[ -f <path> ]` guard around sourcing the user's shellrc was unquoted. When
// ZDOTDIR contains spaces (e.g. ".../Application Support/..."), the unquoted
// path expands to multiple words and `[` fails with "too many arguments", so
// the user's real shellrc never gets sourced.
func TestWriteDevboxShellrcZDOTDIRWithSpaces(t *testing.T) {
	// A ZDOTDIR with a space, like the one some terminal integrations inject.
	zdotdir := filepath.Join(t.TempDir(), "Application Support", "zsh")
	if err := os.MkdirAll(zdotdir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZDOTDIR", zdotdir)

	zshrcPath := filepath.Join(zdotdir, ".zshrc")
	if err := os.WriteFile(zshrcPath, []byte("# user zshrc"), 0o644); err != nil {
		t.Fatalf("Failed to create test .zshrc: %v", err)
	}

	shell := initShellBinaryFields("/usr/bin/zsh")
	shell.devbox = &Devbox{projectDir: "/test/project"}
	shell.projectDir = "/test/project"

	shellrcPath, err := shell.writeDevboxShellrc()
	if err != nil {
		t.Fatalf("Failed to write devbox shellrc: %v", err)
	}
	content, err := os.ReadFile(shellrcPath)
	if err != nil {
		t.Fatalf("Failed to read generated shellrc: %v", err)
	}
	contentStr := string(content)

	// The guard must quote the path so the space doesn't split into words.
	wantGuard := `if [ -f "` + zshrcPath + `" ]; then`
	if !strings.Contains(contentStr, wantGuard) {
		t.Errorf("expected quoted guard %q in generated shellrc:\n%s", wantGuard, contentStr)
	}

	// Run the actual generated guard line through /bin/sh to prove it doesn't
	// error with "too many arguments" on a space-containing path.
	var guardLine string
	for _, line := range strings.Split(contentStr, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "if [ -f ") {
			guardLine = strings.TrimSpace(line) + " echo sourced; fi"
			break
		}
	}
	if guardLine == "" {
		t.Fatalf("could not find guard line in generated shellrc:\n%s", contentStr)
	}
	out, err := exec.Command("/bin/sh", "-c", guardLine).CombinedOutput()
	if err != nil {
		t.Fatalf("guard line failed to execute (%v): %s\nline: %s", err, out, guardLine)
	}
	if strings.TrimSpace(string(out)) != "sourced" {
		t.Errorf("guard line did not take the true branch; output: %q\nline: %s", out, guardLine)
	}
}
