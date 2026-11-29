// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package skill

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestContentFrontmatter(t *testing.T) {
	content := Content()
	if strings.Contains(content, "{{DEVBOX_VERSION}}") {
		t.Error("version placeholder was not replaced")
	}
	parts := strings.SplitN(content, "---\n", 3)
	if len(parts) != 3 || parts[0] != "" {
		t.Fatal("SKILL.md must start with YAML frontmatter")
	}
	fm := parts[1]
	if !regexp.MustCompile(`(?m)^name: ` + Name + `$`).MatchString(fm) {
		t.Errorf("frontmatter name must be %q", Name)
	}
	m := regexp.MustCompile(`(?m)^description: (.+)$`).FindStringSubmatch(fm)
	if m == nil || len(m[1]) > 1024 {
		t.Error("frontmatter needs a description of at most 1024 characters")
	}
	if !strings.Contains(fm, managedMarker) {
		t.Error("frontmatter is missing the managed-by marker")
	}
	if got := parseVersion([]byte(content)); got != Version {
		t.Errorf("SKILL.md metadata.version = %d, want skill.Version = %d (bump both together)", got, Version)
	}
	// Agent Skills recommends keeping SKILL.md under 500 lines. Ours should
	// stay much leaner than that.
	if n := strings.Count(content, "\n"); n > 200 {
		t.Errorf("SKILL.md has %d lines, keep it under 200", n)
	}
}

func TestInstallUninstallProject(t *testing.T) {
	root := t.TempDir()
	results, err := Install(ScopeProject, root, false)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, results, StatusCreated, StatusCreated)
	for _, rel := range []string{".agents/skills/devbox/SKILL.md", ".claude/skills/devbox/SKILL.md"} {
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != Content() {
			t.Errorf("%s has unexpected contents", rel)
		}
	}
	assertStates(t, root, StateCurrent, StateCurrent)

	results, err = Install(ScopeProject, root, false)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, results, StatusUnchanged, StatusUnchanged)

	// An older devbox-managed version gets updated.
	old := filepath.Join(root, ".claude/skills/devbox/SKILL.md")
	writeFile(t, old, "---\nname: devbox\nmetadata:\n  managed-by: devbox\n---\nold\n")
	results, err = Install(ScopeProject, root, false)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, results, StatusUnchanged, StatusUpdated)

	results, err = Uninstall(ScopeProject, root, false)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, results, StatusRemoved, StatusRemoved)
	if _, err := os.Stat(filepath.Join(root, ".agents/skills/devbox")); !os.IsNotExist(err) {
		t.Error("empty skill directory was not removed")
	}
	assertStates(t, root, StateMissing, StateMissing)
}

func TestInstallKeepsUserSkill(t *testing.T) {
	root := t.TempDir()
	mine := filepath.Join(root, ".agents/skills/devbox/SKILL.md")
	writeFile(t, mine, "---\nname: devbox\n---\nmy own skill\n")

	results, err := Install(ScopeProject, root, false)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, results, StatusSkipped, StatusCreated)

	results, err = Uninstall(ScopeProject, root, false)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, results, StatusSkipped, StatusRemoved)
	if _, err := os.Stat(mine); err != nil {
		t.Error("uninstall removed a SKILL.md that devbox didn't write")
	}

	results, err = Install(ScopeProject, root, true)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, results, StatusUpdated, StatusCreated)
}

func TestInstallSymlinkedSkillsDir(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".agents/skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../.agents/skills", filepath.Join(root, ".claude/skills")); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	results, err := Install(ScopeProject, root, false)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, results, StatusCreated)
}

func TestUserScopeHonorsClaudeConfigDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "claude-config"))
	dirs, err := Dirs(ScopeUser, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join(home, ".agents", "skills"),
		filepath.Join(home, "claude-config", "skills"),
	}
	if strings.Join(dirs, ",") != strings.Join(want, ",") {
		t.Errorf("Dirs(ScopeUser) = %v, want %v", dirs, want)
	}
}

func assertStatuses(t *testing.T, results []Result, want ...Status) {
	t.Helper()
	got := make([]Status, len(results))
	for i, r := range results {
		got[i] = r.Status
	}
	if len(got) != len(want) {
		t.Fatalf("got statuses %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("got statuses %v, want %v", got, want)
		}
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInstallDoesNotWriteThroughSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "bashrc")
	writeFile(t, outside, "export SECRET=1\n")

	link := filepath.Join(root, ".agents/skills/devbox/SKILL.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Skip("symlinks not supported:", err)
	}

	results, err := Install(ScopeProject, root, false)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, results, StatusSkipped, StatusCreated)

	// --force replaces the link with a regular file and leaves the target alone.
	if _, err := Install(ScopeProject, root, true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(outside); string(b) != "export SECRET=1\n" {
		t.Errorf("install wrote through a symlink to %s", outside)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Errorf("SKILL.md symlink was not replaced with a regular file")
	}

	// A dangling link is not followed either.
	dangling := filepath.Join(t.TempDir(), "created-by-devbox")
	other := filepath.Join(root, ".claude/skills/devbox/SKILL.md")
	if err := os.Remove(other); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dangling, other); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(ScopeProject, root, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dangling); !os.IsNotExist(err) {
		t.Errorf("install created %s through a dangling symlink", dangling)
	}
}

func TestInstallRejectsSkillDirOutsideProject(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, ".agents/skills")); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	if _, err := Install(ScopeProject, root, true); err == nil {
		t.Fatal("Install succeeded for a skills directory outside the project")
	}
	if _, err := os.Stat(filepath.Join(outside, "devbox")); !os.IsNotExist(err) {
		t.Error("install created files outside the project")
	}
}

func TestParseVersion(t *testing.T) {
	cases := map[string]int{
		"---\nname: devbox\nmetadata:\n  managed-by: devbox\n  version: \"7\"\n---\nbody\n": 7,
		"---\nname: devbox\nmetadata:\n  version: 12\n---\n":                                12,
		// Skills written before versioning only recorded the devbox version.
		"---\nname: devbox\nmetadata:\n  managed-by: devbox\n  devbox-version: \"0.17.0\"\n---\n": 0,
		// A "version:" line in the body isn't frontmatter.
		"---\nname: devbox\n---\n\n  version: 9\n": 0,
		"no frontmatter": 0,
	}
	for in, want := range cases {
		if got := parseVersion([]byte(in)); got != want {
			t.Errorf("parseVersion(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestInstallVersions(t *testing.T) {
	root := t.TempDir()
	agents := filepath.Join(root, ".agents/skills/devbox/SKILL.md")
	claude := filepath.Join(root, ".claude/skills/devbox/SKILL.md")
	newer := fmt.Sprintf("---\nname: devbox\nmetadata:\n  managed-by: devbox\n  version: \"%d\"\n---\nnewer\n", Version+1)
	older := "---\nname: devbox\nmetadata:\n  managed-by: devbox\n  devbox-version: \"0.17.0\"\n---\nolder\n"
	writeFile(t, agents, newer)
	writeFile(t, claude, older)
	assertStates(t, root, StateNewer, StateOutdated)

	// Install updates the older copy but doesn't downgrade the newer one.
	results, err := Install(ScopeProject, root, false)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, results, StatusNewer, StatusUpdated)
	if b, _ := os.ReadFile(agents); string(b) != newer {
		t.Error("install downgraded a newer skill without --force")
	}
	assertStates(t, root, StateNewer, StateCurrent)

	// --force downgrades it.
	results, err = Install(ScopeProject, root, true)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, results, StatusUpdated, StatusUnchanged)
	assertStates(t, root, StateCurrent, StateCurrent)
}

func TestCheckUnmanaged(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".agents/skills/devbox/SKILL.md"), "---\nname: devbox\n---\nmine\n")
	assertStates(t, root, StateUnmanaged, StateMissing)
}

func assertStates(t *testing.T, root string, want ...State) {
	t.Helper()
	installed, err := Check(ScopeProject, root)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]State, len(installed))
	for i, in := range installed {
		got[i] = in.State
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("Check states = %v, want %v", got, want)
	}
}

func TestUpdateOutdatedOnlyTouchesOutdated(t *testing.T) {
	root := t.TempDir()
	agents := filepath.Join(root, ".agents/skills/devbox/SKILL.md")
	claude := filepath.Join(root, ".claude/skills/devbox/SKILL.md")
	older := "---\nname: devbox\nmetadata:\n  managed-by: devbox\n---\nolder\n"
	edited := Content() + "\nmy local notes\n"
	writeFile(t, agents, older)
	writeFile(t, claude, edited)

	results, err := UpdateOutdated(ScopeProject, root)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, results, StatusUpdated)
	if b, _ := os.ReadFile(agents); string(b) != Content() {
		t.Error("outdated copy was not updated")
	}
	if b, _ := os.ReadFile(claude); string(b) != edited {
		t.Error("UpdateOutdated overwrote an edited copy that was already current")
	}

	// A missing copy is not created.
	empty := t.TempDir()
	results, err = UpdateOutdated(ScopeProject, empty)
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, results)
	if _, err := os.Stat(filepath.Join(empty, ".agents")); !os.IsNotExist(err) {
		t.Error("UpdateOutdated created a missing copy")
	}
}
