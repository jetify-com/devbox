// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package services

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"runtime/pprof"
	"strings"
	"syscall"
	"testing"

	"go.jetify.com/devbox/internal/envir"
)

func TestLockFileTimeout(t *testing.T) {
	holder, err := os.CreateTemp(t.TempDir(), "lock")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Close() })
	if err := syscall.Flock(int(holder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}

	contender, err := os.OpenFile(holder.Name(), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = contender.Close() })
	if err := lockFile(contender); err == nil || !strings.Contains(err.Error(), "file lock timed out") {
		t.Fatalf("lockFile() = %v, want timeout", err)
	}
	if err := holder.Close(); err != nil {
		t.Fatal(err)
	}

	probe, err := os.OpenFile(holder.Name(), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	if err := syscall.Flock(int(probe.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Errorf("cannot acquire lock after timed-out attempt: %v", err)
	}

	var stacks bytes.Buffer
	if err := pprof.Lookup("goroutine").WriteTo(&stacks, 2); err != nil {
		t.Fatal(err)
	}
	for stack := range strings.SplitSeq(stacks.String(), "\n\n") {
		if strings.Contains(stack, "created by go.jetify.com/devbox/internal/services.lockFile") {
			t.Errorf("lockFile left a goroutine running after timeout:\n%s", stack)
		}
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
