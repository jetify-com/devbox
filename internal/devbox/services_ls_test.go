// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package devbox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/f1bonacc1/process-compose/src/types"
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

func TestListRunningServicesIsSortedByName(t *testing.T) {
	box := devboxForTesting(t)
	dataHome := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataHome)

	// process-compose answers /processes in Go map order, which is random.
	states := types.ProcessesState{}
	for _, name := range []string{"c", "a", "d", "b"} {
		states.States = append(states.States, types.ProcessState{Name: name})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(states)
	}))
	defer server.Close()
	addr, ok := server.Listener.Addr().(*net.TCPAddr)
	require.True(t, ok)

	// Register the server as this project's process manager, using our own PID
	// so that it looks alive.
	registryDir := filepath.Join(dataHome, "devbox", "global")
	require.NoError(t, os.MkdirAll(registryDir, 0o755))
	registry := fmt.Sprintf(`{%q: {"pid": %d, "port": %d}}`, box.projectDir, os.Getpid(), addr.Port)
	err := os.WriteFile(filepath.Join(registryDir, "process-compose.json"), []byte(registry), 0o644)
	require.NoError(t, err)

	stderr := &bytes.Buffer{}
	box.stderr = stderr
	require.NoError(t, box.ListServices(context.Background(), true))

	names := []string{}
	_, table, found := strings.Cut(stderr.String(), "EXIT CODE\n")
	require.True(t, found, "unexpected output:\n%s", stderr)
	for _, row := range strings.Split(strings.TrimSpace(table), "\n") {
		names = append(names, strings.Fields(row)[1])
	}
	require.Equal(t, []string{"a", "b", "c", "d"}, names)
}
