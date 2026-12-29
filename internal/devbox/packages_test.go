package devbox

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.jetify.com/devbox/internal/plugin"
)

func TestRemoveFromConfigRemovesPluginFilesByCanonicalName(t *testing.T) {
	tests := []struct {
		name        string
		pkg         string
		virtenvName string
		wantRemoved bool
	}{
		{name: "versioned package", pkg: "nodejs@20", virtenvName: "nodejs", wantRemoved: true},
		{name: "unversioned package", pkg: "python", virtenvName: "python", wantRemoved: true},
		{name: "non-devbox package leaves virtenv", pkg: "github:NixOS/nixpkgs/12345#hello", virtenvName: "hello", wantRemoved: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			box := devboxForTesting(t)
			box.cfg.PackageMutator().Add(tt.pkg)

			virtenv := filepath.Join(box.projectDir, plugin.VirtenvPath)
			pkgDir := filepath.Join(virtenv, tt.virtenvName)
			binFile := filepath.Join(pkgDir, "bin", "tool")
			require.NoError(t, os.MkdirAll(filepath.Dir(binFile), 0o755))
			require.NoError(t, os.WriteFile(binFile, nil, 0o755))
			link := filepath.Join(virtenv, "bin", "tool")
			require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
			require.NoError(t, os.Symlink(binFile, link))

			require.NoError(t, box.removeFromConfig(tt.pkg))
			require.NoError(t, plugin.RemoveInvalidSymlinks(box.projectDir))

			if tt.wantRemoved {
				require.NoDirExists(t, pkgDir)
				_, err := os.Lstat(link)
				require.ErrorIs(t, err, fs.ErrNotExist)
			} else {
				require.DirExists(t, pkgDir)
				require.FileExists(t, link)
			}
		})
	}
}
