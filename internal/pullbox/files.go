// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package pullbox

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"go.jetify.com/devbox/internal/cmdutil"
	"go.jetify.com/devbox/internal/devconfig"
	"go.jetify.com/devbox/internal/devconfig/configfile"
)

func (p *pullbox) copyToProfile(src string) error {
	srcFileInfo, err := os.Stat(src)
	if err != nil {
		return errors.WithStack(err)
	}

	var srcFiles []fs.FileInfo
	if srcFileInfo.IsDir() {
		entries, err := os.ReadDir(src)
		if err != nil {
			return errors.WithStack(err)
		}
		for _, entry := range entries {
			info, err := entry.Info()
			if err != nil {
				return errors.WithStack(err)
			}
			srcFiles = append(srcFiles, info)
		}
	} else {
		srcFiles = []fs.FileInfo{srcFileInfo}
	}

	// Copy into a staging directory and only then replace the profile, so that
	// a failed copy leaves the profile untouched and a src inside the profile is
	// read before the profile is removed. The staging directory is a sibling of
	// the profile so that it can be renamed into place.
	profileDir := filepath.Clean(p.ProjectDir())
	staging, err := os.MkdirTemp(filepath.Dir(profileDir), ".devbox-pull-*")
	if err != nil {
		return errors.WithStack(err)
	}
	defer os.RemoveAll(staging) // no-op once staging has been renamed

	for _, srcFile := range srcFiles {
		srcPath := src
		if srcFileInfo.IsDir() {
			srcPath = filepath.Join(src, srcFile.Name())
		}
		cmd := cmdutil.CommandTTY("cp", "-rf", srcPath, staging)
		if err := cmd.Run(); err != nil {
			return errors.WithStack(err)
		}
	}
	return replaceDir(staging, profileDir)
}

// replaceDir moves staging to dir, replacing dir and keeping its file mode.
func replaceDir(staging, dir string) error {
	mode := fs.FileMode(0o755)
	if info, err := os.Stat(dir); err == nil {
		mode = info.Mode()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return errors.WithStack(err)
	}
	if err := os.Chmod(staging, mode); err != nil {
		return errors.WithStack(err)
	}

	// Move the old directory aside instead of removing it first, so that it can
	// be restored if the swap fails.
	backup := staging + ".old"
	if err := os.Rename(dir, backup); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errors.WithStack(err)
	}
	if err := os.Rename(staging, dir); err != nil {
		_ = os.Rename(backup, dir)
		return errors.WithStack(err)
	}
	return errors.WithStack(os.RemoveAll(backup))
}

func profileIsNotEmpty(path string) (bool, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return false, errors.WithStack(err)
	}
	for _, entry := range entries {
		if !slices.Contains(configfile.ValidNames, entry.Name()) ||
			isModifiedConfig(filepath.Join(path, entry.Name())) {
			return true, nil
		}
	}
	return false, nil
}

func isModifiedConfig(path string) bool {
	if slices.Contains(configfile.ValidNames, filepath.Base(path)) {
		return !devconfig.IsDefault(path)
	}
	return false
}

// urlIsArchive checks if a file URL points to an archive file
func urlIsArchive(url string) (bool, error) {
	response, err := http.Head(url)
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	contentType := response.Header.Get("Content-Type")
	return strings.Contains(contentType, "tar") ||
		strings.Contains(contentType, "zip") ||
		strings.Contains(contentType, "octet-stream"), nil
}
