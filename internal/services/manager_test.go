// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package services

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.jetify.com/devbox/internal/envir"
)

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

// TestLockFileTimeoutLeavesNothingBehind verifies that a lock attempt that
// times out closes its file and leaves no goroutine blocked in flock, which
// would otherwise take the lock later or block forever.
func TestLockFileTimeoutLeavesNothingBehind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	holder := openLockTestFile(t, path)
	if err := syscall.Flock(int(holder.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	goroutinesBefore := runtime.NumGoroutine()

	waiter := openLockTestFile(t, path)
	err := lockFileWithTimeout(waiter, 100*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("lockFileWithTimeout() error = %v, want a timeout", err)
	}
	if err := waiter.Close(); !errors.Is(err, os.ErrClosed) {
		t.Errorf("file was not closed after the timeout: Close() = %v", err)
	}

	if err := syscall.Flock(int(holder.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	next := openLockTestFile(t, path)
	if err := lockFileWithTimeout(next, time.Second); err != nil {
		t.Fatalf("lockFileWithTimeout() after release error = %v", err)
	}
	next.Close()

	deadline := time.Now().Add(time.Second)
	for runtime.NumGoroutine() > goroutinesBefore {
		if time.Now().After(deadline) {
			t.Fatalf("goroutines = %d after the timed-out lock, want at most %d",
				runtime.NumGoroutine(), goroutinesBefore)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestLockFileWaitsForRelease verifies that lockFile keeps retrying while
// another file holds the lock and succeeds once it is released.
func TestLockFileWaitsForRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	holder := openLockTestFile(t, path)
	if err := syscall.Flock(int(holder.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	holderFd := int(holder.Fd())
	released := make(chan error, 1)
	go func() {
		time.Sleep(200 * time.Millisecond)
		released <- syscall.Flock(holderFd, syscall.LOCK_UN)
	}()

	waiter := openLockTestFile(t, path)
	err := lockFileWithTimeout(waiter, 5*time.Second)
	if releaseErr := <-released; releaseErr != nil {
		t.Fatal(releaseErr)
	}
	if err != nil {
		t.Fatalf("lockFileWithTimeout() error = %v, want the lock after release", err)
	}
}

func openLockTestFile(t *testing.T, path string) *os.File {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0o664)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}
