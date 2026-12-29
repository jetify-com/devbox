// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package services

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.jetify.com/devbox/internal/envir"
)

func TestStopProcessManagerPersistsState(t *testing.T) {
	tests := []struct {
		name     string
		running  bool
		readOnly bool
	}{
		{name: "stops process and removes state", running: true},
		{name: "reports a write failure after signaling", running: true, readOnly: true},
		{name: "removes stale state after a signal failure"},
		{name: "reports both failures", readOnly: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// This PID exceeds the Linux and macOS PID limits.
			pid := 1<<31 - 1
			if test.running {
				cmd := exec.CommandContext(t.Context(), "sleep", "30")
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				pid = cmd.Process.Pid
				t.Cleanup(func() {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				})
			}

			configPath := filepath.Join(t.TempDir(), "process-compose.json")
			configFile, err := os.Create(configPath)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = configFile.Close() })

			const projectDir = "/project"
			config := newGlobalProcessComposeConfig()
			config.Instances[projectDir] = instance{Pid: pid, Port: 1234}
			other := instance{Pid: 1, Port: 1235}
			config.Instances["/other"] = other
			if err := writeGlobalProcessComposeJSON(config, configFile); err != nil {
				t.Fatal(err)
			}
			if err := configFile.Close(); err != nil {
				t.Fatal(err)
			}
			if test.readOnly {
				configFile, err = os.Open(configPath)
			} else {
				configFile, err = os.OpenFile(configPath, os.O_WRONLY, 0)
			}
			if err != nil {
				t.Fatal(err)
			}

			var output bytes.Buffer
			err = stopProcessManager(configFile, projectDir, &output)
			var pathErr *os.PathError
			if got := errors.As(err, &pathErr); got != test.readOnly {
				t.Errorf("stopProcessManager() = %v, want state file error: %v", err, test.readOnly)
			}
			if got := errors.Is(err, os.ErrProcessDone); got == test.running {
				t.Errorf("stopProcessManager() = %v, want process error: %v", err, !test.running)
			}
			wantSuccess := test.running && !test.readOnly
			if (err == nil) != wantSuccess || strings.Contains(output.String(), "stopped successfully") != wantSuccess {
				t.Errorf("stopProcessManager() = %v, output = %q, want success: %v", err, &output, wantSuccess)
			}
			updated := readGlobalProcessComposeJSON(configFile)
			if _, exists := updated.Instances[projectDir]; exists != test.readOnly {
				t.Errorf("config has project entry: %v, want %v", exists, test.readOnly)
			}
			if got := updated.Instances["/other"]; got != other {
				t.Errorf("unrelated project = %+v, want %+v", got, other)
			}
		})
	}
}

func TestStopAllProcessManagersWritesToProvidedWriter(t *testing.T) {
	t.Setenv(envir.XDGDataHome, t.TempDir())
	configFile, err := openGlobalConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	config := newGlobalProcessComposeConfig()
	config.Instances["/project"] = instance{Pid: 1<<31 - 1, Port: 1234}
	err = writeGlobalProcessComposeJSON(config, configFile)
	_ = configFile.Close()
	if err != nil {
		t.Fatal(err)
	}

	var output bytes.Buffer
	if err := StopAllProcessManagers(t.Context(), &output); err != nil {
		t.Fatal(err)
	}
	want := "process-compose is not running. To start it, run `devbox services up`\n"
	if got := output.String(); got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

// TestGetProcessManagerPortReleasesLock verifies that GetProcessManagerPort
// releases the global config file lock, so that it can be called repeatedly
// in the same process (e.g. `devbox services start a b`).
func TestGetProcessManagerPortReleasesLock(t *testing.T) {
	t.Setenv(envir.XDGDataHome, t.TempDir())

	projectDir := t.TempDir()
	configFile, err := openGlobalConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	config := newGlobalProcessComposeConfig()
	config.Instances[projectDir] = instance{Pid: 1, Port: 1234}
	if err := writeGlobalProcessComposeJSON(config, configFile); err != nil {
		t.Fatal(err)
	}
	configFile.Close()

	for range 2 {
		port, err := GetProcessManagerPort(projectDir)
		if err != nil {
			t.Fatalf("GetProcessManagerPort() error = %v", err)
		}
		if port != 1234 {
			t.Errorf("GetProcessManagerPort() = %d, want 1234", port)
		}
	}
}

// TestRunProcessManagerInForegroundRemovesInstanceOnError verifies that the
// project's entry is removed from the global config even when process-compose
// exits with an error.
func TestRunProcessManagerInForegroundRemovesInstanceOnError(t *testing.T) {
	for _, exitCode := range []string{"0", "1", "2"} {
		t.Run("exit"+exitCode, func(t *testing.T) {
			t.Setenv(envir.XDGDataHome, t.TempDir())
			projectDir := t.TempDir()

			configFile, err := openGlobalConfigFile()
			if err != nil {
				t.Fatal(err)
			}
			config := readGlobalProcessComposeJSON(configFile)
			config.File = configFile

			cmd := exec.Command("sh", "-c", "exit "+exitCode)
			_ = runProcessManagerInForeground(cmd, config, 1234, projectDir, io.Discard)

			configFile, err = openGlobalConfigFile()
			if err != nil {
				t.Fatal(err)
			}
			defer configFile.Close()
			if _, ok := readGlobalProcessComposeJSON(configFile).Instances[projectDir]; ok {
				t.Errorf("instance for %s was not removed from global config", projectDir)
			}
		})
	}
}
