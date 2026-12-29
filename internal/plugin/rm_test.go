package plugin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRemoveStaysUnderVirtenv(t *testing.T) {
	projectDir := t.TempDir()
	virtenv := filepath.Join(projectDir, VirtenvPath)
	// ../keep from virtenv is .devbox/keep, so this is the directory a traversal would delete.
	outside := filepath.Join(virtenv, "..", "keep")
	require.NoError(t, os.MkdirAll(filepath.Join(virtenv, "nodejs"), 0o755))
	require.NoError(t, os.MkdirAll(outside, 0o755))

	require.NoError(t, Remove(projectDir, []string{"nodejs", "", ".", "..", "../keep"}))

	require.NoDirExists(t, filepath.Join(virtenv, "nodejs"))
	require.DirExists(t, virtenv)
	require.DirExists(t, outside)
}
