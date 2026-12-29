// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package boxcli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanRemovesDevboxArtifacts(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "devbox.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".devbox", "gen"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".envrc"), []byte("eval \"$(devbox generate direnv --print-envrc)\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Chdir(dir)

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	root := RootCmd()
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetArgs([]string{"clean", "--force"})
	if err := root.Execute(); err != nil {
		t.Fatalf("clean: %v", err)
	}

	for _, name := range []string{"devbox.json", ".devbox", ".envrc"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s still exists after clean", name)
		}
	}
}

func TestCleanDevboxJsonc(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "devbox.jsonc"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Chdir(dir)

	root := RootCmd()
	root.SetArgs([]string{"clean", "--force"})
	if err := root.Execute(); err != nil {
		t.Fatalf("clean: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "devbox.jsonc")); err == nil {
		t.Error("devbox.jsonc still exists after clean")
	}
}

func TestCleanNothingToCleanWarns(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	root := RootCmd()
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetArgs([]string{"clean", "--force"})
	if err := root.Execute(); err != nil {
		t.Fatalf("clean: %v", err)
	}
	if !strings.Contains(stderr.String(), "No devbox files found") {
		t.Errorf("expected warning, got stderr %q", stderr.String())
	}
}

func TestCleanWithConfigFlag(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "devbox.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".envrc"), []byte(`eval "$(devbox generate direnv --print-envrc)"\n`), 0o644); err != nil {
		t.Fatal(err)
	}

	root := RootCmd()
	root.SetArgs([]string{"clean", "--force", "--config", dir})
	if err := root.Execute(); err != nil {
		t.Fatalf("clean: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "devbox.json")); err == nil {
		t.Error("devbox.json still exists after clean with --config")
	}
	if _, err := os.Stat(filepath.Join(dir, ".envrc")); err == nil {
		t.Error(".envrc still exists after clean with --config")
	}
}
