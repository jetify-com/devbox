// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package generate

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.jetify.com/devbox/internal/devbox/devopt"
)

var trickyEnv = map[string]string{
	"SPACE":  "hello world",
	"QUOTE":  "it's",
	"DOLLAR": "cost $HOME",
	"SEMI":   "a;b",
	"PLAIN":  "y",
}

// trickyEnvArgs is trickyEnv as devbox should receive it, sorted by name.
var trickyEnvArgs = []string{
	"--env", "DOLLAR=cost $HOME",
	"--env", "PLAIN=y",
	"--env", "QUOTE=it's",
	"--env", "SEMI=a;b",
	"--env", "SPACE=hello world",
}

// devboxArgs runs script in bash with stubs for devbox and the direnv stdlib,
// and returns the arguments of every devbox and dotenv_if_exists call.
func devboxArgs(t *testing.T, script string) []string {
	t.Helper()
	stubs := `
devbox() { printf '%s\n' "$@" >> "$ARGS_FILE"; }
dotenv_if_exists() { printf '%s\n' dotenv "$@" >> "$ARGS_FILE"; }
watch_file() { :; }
use() { "use_$1"; }
`
	argsFile := filepath.Join(t.TempDir(), "args")
	cmd := exec.Command("bash", "-c", stubs+script)
	cmd.Env = append(os.Environ(), "ARGS_FILE="+argsFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bash failed: %v\n%s\nscript:\n%s", err, out, script)
	}
	got, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(got), "\n"), "\n")
}

func TestCreateEnvrcQuotesArgs(t *testing.T) {
	root := t.TempDir()
	envrcDir := filepath.Join(root, "envrc dir")
	configDir := filepath.Join(root, "config dir")
	for _, dir := range []string{envrcDir, configDir} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	err := CreateEnvrc(context.Background(), devopt.EnvrcOpts{
		EnvFlags:  devopt.EnvFlags{EnvMap: trickyEnv, EnvFile: "my file.env"},
		EnvrcDir:  envrcDir,
		ConfigDir: configDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	envrc, err := os.ReadFile(filepath.Join(envrcDir, ".envrc"))
	if err != nil {
		t.Fatal(err)
	}

	want := slices.Concat(
		[]string{"generate", "direnv", "--print-envrc"},
		trickyEnvArgs,
		[]string{"--env-file", "my file.env", "--config", "../config dir"},
	)
	if got := devboxArgs(t, string(envrc)); !slices.Equal(got, want) {
		t.Errorf("devbox args = %q, want %q\n.envrc:\n%s", got, want, envrc)
	}
}

func TestEnvrcContentQuotesArgs(t *testing.T) {
	buf := &bytes.Buffer{}
	err := EnvrcContent(buf, devopt.EnvFlags{EnvMap: trickyEnv, EnvFile: "my file.env"}, "../config dir")
	if err != nil {
		t.Fatal(err)
	}

	want := slices.Concat(
		[]string{"shellenv", "--init-hook", "--install", "--no-refresh-alias"},
		trickyEnvArgs,
		[]string{"--config", "../config dir", "dotenv", "my file.env"},
	)
	if got := devboxArgs(t, buf.String()); !slices.Equal(got, want) {
		t.Errorf("devbox args = %q, want %q\ncontent:\n%s", got, want, buf)
	}
}

func TestEnvrcContentWithoutEnvFile(t *testing.T) {
	buf := &bytes.Buffer{}
	if err := EnvrcContent(buf, devopt.EnvFlags{}, ""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "dotenv_if_exists") {
		t.Errorf("content loads an env file that was never set:\n%s", buf)
	}
}
