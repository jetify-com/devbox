// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package pullbox

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.jetify.com/devbox/internal/devbox/devopt"
)

type fakeProject string

func (f fakeProject) ProjectDir() string { return string(f) }

func newProfile(t *testing.T) (*pullbox, string) {
	t.Helper()
	profile := filepath.Join(t.TempDir(), "default")
	writeFile(t, filepath.Join(profile, "devbox.json"), "old")
	return New(fakeProject(profile), devopt.PullboxOpts{}), profile
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func assertFile(t *testing.T, path, content string) {
	t.Helper()
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, content, string(got))
}

func TestCopyToProfileReplacesContents(t *testing.T) {
	p, profile := newProfile(t)
	writeFile(t, filepath.Join(profile, "stale"), "stale")
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "devbox.json"), "new")

	require.NoError(t, p.copyToProfile(src))

	assertFile(t, filepath.Join(profile, "devbox.json"), "new")
	assert.NoFileExists(t, filepath.Join(profile, "stale"))
	// No staging or backup directories are left next to the profile.
	siblings, err := os.ReadDir(filepath.Dir(profile))
	require.NoError(t, err)
	assert.Len(t, siblings, 1)
}

func TestCopyToProfileKeepsProfileWhenCopyFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read files without read permission")
	}
	p, profile := newProfile(t)
	src := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(src, "devbox.json"), []byte("new"), 0o000))

	require.Error(t, p.copyToProfile(src))

	assertFile(t, filepath.Join(profile, "devbox.json"), "old")
	siblings, err := os.ReadDir(filepath.Dir(profile))
	require.NoError(t, err)
	assert.Len(t, siblings, 1)
}

func TestCopyToProfileFromInsideProfile(t *testing.T) {
	p, profile := newProfile(t)
	src := filepath.Join(profile, "nested")
	writeFile(t, filepath.Join(src, "devbox.json"), "new")

	require.NoError(t, p.copyToProfile(src))

	assertFile(t, filepath.Join(profile, "devbox.json"), "new")
}
