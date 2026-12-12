package multi

import (
	"os"
	"path/filepath"
	"testing"

	"go.jetify.com/devbox/internal/cuecfg"
	"go.jetify.com/devbox/internal/lock"
)

// TestSyncLockfilesOnlyRequestedPackages ensures that when specific packages
// are requested, unversioned or flake entries are not synced along with them.
func TestSyncLockfilesOnlyRequestedPackages(t *testing.T) {
	const (
		oldTime = "2024-01-01T00:00:00Z"
		newTime = "2024-06-01T00:00:00Z"
	)
	keys := []string{"go@latest", "hello", "github:numtide/flake-utils"}
	writeLock := func(dir, lastModified string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		f := lock.File{LockFileVersion: "1", Packages: map[string]*lock.Package{}}
		for _, key := range keys {
			f.Packages[key] = &lock.Package{LastModified: lastModified, Resolved: key + "-" + lastModified}
		}
		path := filepath.Join(dir, "devbox.lock")
		if err := cuecfg.WriteFile(path, &f); err != nil {
			t.Fatal(err)
		}
		return path
	}

	root := t.TempDir()
	oldLock := writeLock(filepath.Join(root, "old"), oldTime)
	writeLock(filepath.Join(root, "new"), newTime)

	// SyncLockfiles walks the current working directory.
	t.Chdir(root)

	if err := SyncLockfiles([]string{"go"}); err != nil {
		t.Fatalf("SyncLockfiles() error: %v", err)
	}

	var got lock.File
	if err := cuecfg.ParseFile(oldLock, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"go@latest":                  newTime,
		"hello":                      oldTime,
		"github:numtide/flake-utils": oldTime,
	}
	for key, wantTime := range want {
		if gotTime := got.Packages[key].LastModified; gotTime != wantTime {
			t.Errorf("Packages[%q].LastModified = %q, want %q", key, gotTime, wantTime)
		}
	}
}

// TestSyncLockfilesNullPackage checks that a null package entry in one
// devbox.lock doesn't crash the sync, and the real entries still get synced.
// "hello" is null in the old lockfile but valid in the new one, so it reaches
// the update loop in SyncLockfiles. "gone" is null everywhere, so it is only
// skipped when collecting the latest packages.
func TestSyncLockfilesNullPackage(t *testing.T) {
	root := t.TempDir()
	write := func(dir, content string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "devbox.lock")
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	oldLock := write(filepath.Join(root, "old"), `{"lockfile_version": "1", "packages": {"go@latest": {"last_modified": "2024-01-01T00:00:00Z"}, "hello": null, "gone": null}}`)
	write(filepath.Join(root, "new"), `{"lockfile_version": "1", "packages": {"go@latest": {"last_modified": "2024-06-01T00:00:00Z"}, "hello": {"last_modified": "2024-06-01T00:00:00Z"}, "gone": null}}`)
	write(filepath.Join(root, "empty"), `{"lockfile_version": "1", "packages": null}`)

	t.Chdir(root)

	if err := SyncLockfiles(nil); err != nil {
		t.Fatalf("SyncLockfiles() error: %v", err)
	}

	var got lock.File
	if err := cuecfg.ParseFile(oldLock, &got); err != nil {
		t.Fatal(err)
	}
	if gotTime := got.Packages["go@latest"].LastModified; gotTime != "2024-06-01T00:00:00Z" {
		t.Errorf("go@latest LastModified = %q, want the newer time", gotTime)
	}
	if got.Packages["hello"] != nil {
		t.Errorf("hello = %+v, want it left as null", got.Packages["hello"])
	}
}
