// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package boxcli

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"

	"go.jetify.com/devbox/internal/envir"
)

// TestRootPersistentPreRunRunsForSubcommandsWithOwnHook ensures the root
// command's PersistentPreRun (e.g. --quiet handling) still runs for
// subcommands whose parent declares its own PersistentPreRunE.
func TestRootPersistentPreRunRunsForSubcommandsWithOwnHook(t *testing.T) {
	root := RootCmd()
	generate, _, err := root.Find([]string{"generate"})
	if err != nil {
		t.Fatal(err)
	}
	parentHookRan := false
	generate.PersistentPreRunE = func(*cobra.Command, []string) error {
		parentHookRan = true
		return nil
	}
	quieted := false
	generate.AddCommand(&cobra.Command{
		Use: "test-hooks",
		RunE: func(cmd *cobra.Command, args []string) error {
			quieted = cmd.ErrOrStderr() == io.Discard
			return nil
		},
	})

	root.SetArgs([]string{"generate", "test-hooks", "--quiet"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !parentHookRan {
		t.Error("generate's PersistentPreRunE did not run")
	}
	if !quieted {
		t.Error("root's PersistentPreRun did not run: --quiet was ignored")
	}
}

func TestProjectPinsVersion(t *testing.T) {
	t.Setenv(envir.DevboxConfig, "")

	writeConfig := func(t *testing.T, dir, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "devbox.json"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pinned := t.TempDir()
	writeConfig(t, pinned, `{"devbox_version": "^0.18.0", "packages": []}`)
	unpinned := t.TempDir()
	writeConfig(t, unpinned, `{"packages": []}`)
	child := filepath.Join(pinned, "sub", "dir")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, scenario := range []struct {
		name   string
		args   []string
		cwd    string
		config string
		want   bool
	}{
		{"pinned project", []string{"shell"}, pinned, "", true},
		{"unpinned project", []string{"shell"}, unpinned, "", false},
		{"no project", []string{"shell"}, t.TempDir(), "", false},
		{"pinned project in a parent directory", []string{"shell"}, child, "", true},
		{"config flag wins over the working directory", []string{"shell"}, unpinned, pinned, true},
		{"config flag to an unpinned project", []string{"shell"}, pinned, unpinned, false},
		{"devbox global ignores the working directory", []string{"global", "add"}, pinned, "", false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Chdir(scenario.cwd)
			cmd, _, err := RootCmd().Find(scenario.args)
			if err != nil {
				t.Fatal(err)
			}
			if scenario.config != "" {
				if err := cmd.Flags().Set("config", scenario.config); err != nil {
					t.Fatal(err)
				}
			}
			if got := projectPinsVersion(cmd); got != scenario.want {
				t.Errorf("projectPinsVersion(%q) = %v, want %v", cmd.CommandPath(), got, scenario.want)
			}
		})
	}
}
