// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package devbox

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestListServicesIsSortedByName(t *testing.T) {
	box := devboxForTesting(t)
	// Point XDG_DATA_HOME away from the user's process-compose registry so the
	// command takes the "nothing is running" path.
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	composeFile := "processes:\n"
	for _, name := range []string{"h", "c", "f", "a", "j", "e", "b", "i", "d", "g"} {
		composeFile += "  " + name + ":\n    command: \"true\"\n"
	}
	err := os.WriteFile(filepath.Join(box.projectDir, "process-compose.yaml"), []byte(composeFile), 0o644)
	require.NoError(t, err)

	stderr := &bytes.Buffer{}
	box.stderr = stderr
	require.NoError(t, box.ListServices(context.Background(), true))

	_, listed, found := strings.Cut(stderr.String(), "start them:\n\n")
	require.True(t, found, "unexpected output:\n%s", stderr)
	require.Equal(t,
		[]string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"},
		strings.Fields(listed),
	)
}
