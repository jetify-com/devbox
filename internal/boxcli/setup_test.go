// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package boxcli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestInstallNixSkipsInstallerWhenNixExists(t *testing.T) {
	bin := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bin, "nix"), []byte("#!/bin/sh\n"), 0o755))
	t.Setenv("PATH", bin)

	// A canceled context makes the installer fail before it downloads
	// anything, so reaching it shows up as an error.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stderr := &bytes.Buffer{}
	cmd := &cobra.Command{}
	cmd.SetContext(ctx)
	cmd.SetErr(stderr)

	require.NoError(t, runInstallNixCmd(cmd))
	require.Contains(t, stderr.String(), "Nix is already installed")
}
