// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package boxcli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"go.jetify.com/devbox/internal/skill"
)

const oldSkill = "---\nname: devbox\nmetadata:\n  managed-by: devbox\n  devbox-version: \"0.17.0\"\n---\nold\n"

func TestRefreshSkill(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CI", "")

	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "devbox.json"), []byte(`{"packages": []}`), 0o644); err != nil {
		t.Fatal(err)
	}
	userSkill := filepath.Join(home, ".claude/skills/devbox/SKILL.md")
	projectSkill := filepath.Join(project, ".agents/skills/devbox/SKILL.md")
	for _, path := range []string{userSkill, projectSkill} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(oldSkill), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	root := &cobra.Command{Use: "devbox"}
	skillGroup := &cobra.Command{Use: "skill"}
	root.AddCommand(skillGroup)
	runIn := func(parent *cobra.Command, name string) string {
		t.Helper()
		cmd := &cobra.Command{Use: name}
		parent.AddCommand(cmd)
		cmd.Flags().String("config", project, "")
		var stderr bytes.Buffer
		cmd.SetErr(&stderr)
		refreshSkill(cmd)
		parent.RemoveCommand(cmd)
		return stderr.String()
	}
	run := func(name string) string {
		t.Helper()
		return runIn(root, name)
	}

	// devbox run updates the user's skill but says nothing about the project.
	out := run("run")
	if b, _ := os.ReadFile(userSkill); string(b) != skill.Content() {
		t.Error("user skill was not refreshed")
	}
	if strings.Contains(out, "project") {
		t.Errorf("devbox run printed a project hint: %q", out)
	}
	if _, err := os.Stat(filepath.Join(home, ".agents/skills/devbox")); !os.IsNotExist(err) {
		t.Error("refresh created a user skill copy that wasn't installed")
	}

	// devbox shell hints about the outdated project skill without rewriting it.
	out = run("shell")
	if !strings.Contains(out, "devbox skill install --scope project") {
		t.Errorf("devbox shell didn't hint about the outdated project skill: %q", out)
	}
	if b, _ := os.ReadFile(projectSkill); string(b) != oldSkill {
		t.Error("project skill was rewritten; it should only be hinted about")
	}

	// Other commands don't check at all, including `devbox skill install`.
	if out := run("add"); out != "" {
		t.Errorf("devbox add printed %q", out)
	}
	if out := runIn(skillGroup, "install"); out != "" {
		t.Errorf("devbox skill install printed %q", out)
	}

	// Nothing happens in CI.
	t.Setenv("CI", "true")
	if err := os.WriteFile(userSkill, []byte(oldSkill), 0o644); err != nil {
		t.Fatal(err)
	}
	run("shell")
	if b, _ := os.ReadFile(userSkill); string(b) != oldSkill {
		t.Error("refreshed the user skill in CI")
	}
}
