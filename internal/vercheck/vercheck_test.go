// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package vercheck

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"go.jetify.com/devbox/internal/envir"
)

func TestCheckVersion(t *testing.T) {
	isDevBuild = false
	t.Setenv(envir.XDGCacheHome, t.TempDir())

	// no launcher version or latest-version env var
	t.Run("skip_if_no_launcher_version_or_latest_version", func(t *testing.T) {
		defer os.Unsetenv(envName)
		t.Setenv(envir.LauncherVersion, "")
		t.Setenv(envir.DevboxLatestVersion, "")
		buf := new(bytes.Buffer)
		CheckVersion(buf, "devbox shell", nil)
		if buf.String() != "" {
			t.Errorf("expected empty string, got %q", buf.String())
		}
	})

	t.Run("print_if_launcher_version_outdated", func(t *testing.T) {
		defer os.Unsetenv(envName)
		// set older launcher version
		t.Setenv(envir.LauncherVersion, "v0.1.0")

		buf := new(bytes.Buffer)
		CheckVersion(buf, "devbox shell", nil)
		if !strings.Contains(buf.String(), "New launcher available") {
			t.Errorf("expected notice about new launcher version, got %q", buf.String())
		}
	})

	t.Run("print_launcher_notice_once_per_interval", func(t *testing.T) {
		t.Setenv(envir.XDGCacheHome, t.TempDir())
		t.Setenv(envir.LauncherVersion, "0.2.2")

		for i, want := range []bool{true, false} {
			os.Unsetenv(envName)
			buf := new(bytes.Buffer)
			CheckVersion(buf, "devbox shell", nil)
			if got := strings.Contains(buf.String(), "New launcher available"); got != want {
				t.Errorf("run %d: got notice %v, want %v (output %q)", i, got, want, buf.String())
			}
		}
		os.Unsetenv(envName)
	})

	t.Run("print_if_binary_version_outdated", func(t *testing.T) {
		defer os.Unsetenv(envName)
		// set the launcher version so that it is not outdated
		t.Setenv(envir.LauncherVersion, strings.TrimPrefix(expectedLauncherVersion, "v"))

		// set the latest version to be greater the current binary version
		t.Setenv(envir.DevboxLatestVersion, "0.4.9")

		// mock the existing binary version
		currentDevboxVersion = "v0.4.8"

		buf := new(bytes.Buffer)
		CheckVersion(buf, "devbox shell", nil)
		if !strings.Contains(buf.String(), "New devbox available") {
			t.Errorf("expected notice about new devbox version, got %q", buf.String())
		}
	})

	t.Run("skip_binary_notice_if_project_pins_version", func(t *testing.T) {
		defer os.Unsetenv(envName)
		t.Setenv(envir.LauncherVersion, strings.TrimPrefix(expectedLauncherVersion, "v"))
		t.Setenv(envir.DevboxLatestVersion, "0.4.9")
		currentDevboxVersion = "v0.4.8"

		for _, scenario := range []struct {
			name       string
			isPinned   func() bool
			wantNotice bool
		}{
			{"pinned", func() bool { return true }, false},
			{"not_pinned", func() bool { return false }, true},
		} {
			t.Run(scenario.name, func(t *testing.T) {
				os.Unsetenv(envName)
				buf := new(bytes.Buffer)
				CheckVersion(buf, "devbox shell", scenario.isPinned)
				if got := strings.Contains(buf.String(), "New devbox available"); got != scenario.wantNotice {
					t.Errorf("got notice %v, want %v (output %q)", got, scenario.wantNotice, buf.String())
				}
			})
		}
	})

	t.Run("skip_if_all_versions_up_to_date", func(t *testing.T) {
		defer os.Unsetenv(envName)

		// set the launcher version so that it is not outdated
		t.Setenv(envir.LauncherVersion, strings.TrimPrefix(expectedLauncherVersion, "v"))

		// mock the existing binary version
		currentDevboxVersion = "v0.4.8"

		// set the latest version to the same as the current binary version
		t.Setenv(envir.DevboxLatestVersion, "0.4.8")

		buf := new(bytes.Buffer)
		CheckVersion(buf, "devbox shell", nil)
		if buf.String() != "" {
			t.Errorf("expected empty string, got %q", buf.String())
		}
	})

	t.Run("skip_if_dev_build", func(t *testing.T) {
		defer os.Unsetenv(envName)
		isDevBuild = true
		defer func() { isDevBuild = false }()

		// set older launcher version
		t.Setenv(envir.LauncherVersion, "v0.1.0")

		buf := new(bytes.Buffer)
		CheckVersion(buf, "devbox shell", nil)
		if buf.String() != "" {
			t.Errorf("expected empty string, got %q", buf.String())
		}
	})

	t.Run("skip_if_command_path_skipped", func(t *testing.T) {
		defer os.Unsetenv(envName)

		for _, cmdPath := range commandSkipList {
			cmdPathUnderscored := strings.ReplaceAll(cmdPath, " ", "_")
			t.Run("skip_if_cmd_path_is_"+cmdPathUnderscored, func(t *testing.T) {
				// set older launcher version
				t.Setenv(envir.LauncherVersion, "v0.1.0")

				buf := new(bytes.Buffer)
				CheckVersion(buf, cmdPath, nil)
				if buf.String() != "" {
					t.Errorf("expected empty string, got %q", buf.String())
				}
			})
		}
	})
}
