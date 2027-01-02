// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package devbox

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestRefreshAliasCallingShell checks that the alias is written for the shell
// that runs devbox, even when SHELL is a different one.
func TestRefreshAliasCallingShell(t *testing.T) {
	const helperEnv = "DEVBOX_TEST_REFRESH_ALIAS"
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	switch os.Getenv(helperEnv) {
	case "shell": // Stands in for the shell, and runs "devbox".
		cmd := exec.Command(self, "-test.run=^"+t.Name()+"$")
		cmd.Env = append(os.Environ(), helperEnv+"=devbox")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		return
	case "devbox":
		box := &Devbox{projectDir: "/project"}
		fmt.Println(box.refreshAliasForShell("bash"))
		return
	}

	binary, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		shellEnv string
		want     string
	}{
		{name: "fish", shellEnv: "/bin/zsh", want: "if not type refresh "},
		{name: "fish", shellEnv: "/usr/bin/fish", want: "if not type refresh "},
		{name: "zsh", shellEnv: "/bin/zsh", want: "if ! type refresh "},
	}
	for _, test := range tests {
		t.Run(test.name+" with SHELL="+test.shellEnv, func(t *testing.T) {
			// A process gets its name from the file it runs. Copy the file,
			// because macOS uses the target's name for symlinks.
			shell := filepath.Join(t.TempDir(), test.name)
			if err := os.WriteFile(shell, binary, 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(shell, "-test.run=^TestRefreshAliasCallingShell$")
			cmd.Env = append(os.Environ(), helperEnv+"=shell", "SHELL="+test.shellEnv, "FISH_VERSION=")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if !strings.Contains(string(out), test.want) {
				t.Errorf("got alias:\n%s\nwant it to contain %q", out, test.want)
			}
		})
	}
}
